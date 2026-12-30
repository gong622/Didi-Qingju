package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type spec struct {
	name   string
	method string
	path   string
	body   string
	auth   bool
	admin  bool
}

type clientConfig struct {
	base          string
	authBase      string
	phone         string
	password      string
	adminPhone    string
	adminPassword string
	bikeNo        string
	concurrency   int
	timeout       time.Duration
	keepAlive     bool
	debug         bool
}

type runState struct {
	names   []string
	uid     string
	orderID string
}

type runCtx struct {
	cfg        clientConfig
	specs      []spec
	token      string
	adminToken string
	deadline   time.Time
}

func newClient(cfg clientConfig) *http.Client {
	idle := cfg.concurrency * 2
	if idle < 20 {
		idle = 20
	}
	return &http.Client{Transport: &http.Transport{
		MaxIdleConns:        idle,
		MaxIdleConnsPerHost: idle,
		IdleConnTimeout:     90 * time.Second,
		DisableKeepAlives:   !cfg.keepAlive,
	}, Timeout: cfg.timeout}
}

func login(cfg clientConfig, phone, password string, client *http.Client) (string, string) {
	body := fmt.Sprintf(`{"phone":%q,"password":%q}`, phone, password)
	ctx, cancel := context.WithTimeout(context.Background(), cfg.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.authBase+"/api/v1/auth/login", strings.NewReader(body))
	if err != nil {
		fatal("build login request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		fatal("login request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		fatal("login status %d: %s", resp.StatusCode, string(data))
	}
	var out struct {
		Token  string          `json:"token"`
		UserID json.RawMessage `json:"user_id"`
	}
	if err := json.Unmarshal(data, &out); err != nil || out.Token == "" {
		fatal("login response invalid: %v", err)
	}
	return out.Token, strings.Trim(string(out.UserID), `"`)
}

func buildSpecs(cfg clientConfig, state runState) []spec {
	var specs []spec
	loginBody := fmt.Sprintf(`{"phone":%q,"password":%q}`, cfg.phone, cfg.password)
	for _, name := range state.names {
		switch name {
		case "mixed":
			// 权重（共 20 份）：附近车辆 7 / 扫码 4 / 订单列表 3 / 登录 2 / 位置校验 2 / 活动读 2
			nearby := spec{name: "nearby", method: http.MethodGet, path: "/api/v1/bikes/nearby?latitude=39.996&longitude=116.474&radius_km=2&limit=20"}
			scan := spec{name: "scan", method: http.MethodGet, path: "/api/v1/bikes/scan/" + cfg.bikeNo, auth: true}
			orders := spec{name: "orders", method: http.MethodGet, path: "/api/v1/users/" + state.uid + "/orders", auth: true}
			loginSpec := spec{name: "login", method: http.MethodPost, path: "/api/v1/auth/login", body: loginBody}
			validate := spec{name: "validate", method: http.MethodPost, path: "/api/v1/operation/validate", body: `{"latitude":39.996,"longitude":116.474}`, auth: true}
			for i := 0; i < 7; i++ {
				specs = append(specs, nearby)
			}
			for i := 0; i < 4; i++ {
				specs = append(specs, scan)
			}
			for i := 0; i < 3; i++ {
				specs = append(specs, orders)
			}
			for i := 0; i < 2; i++ {
				specs = append(specs, loginSpec, validate)
			}
			specs = append(specs, spec{name: "coupons", method: http.MethodGet, path: "/api/v1/coupons"})
			specs = append(specs, spec{name: "ridecards", method: http.MethodGet, path: "/api/v1/ride-cards"})
		case "login":
			specs = append(specs, spec{name: name, method: http.MethodPost, path: "/api/v1/auth/login", body: loginBody})
		case "nearby":
			specs = append(specs, spec{name: name, method: http.MethodGet, path: "/api/v1/bikes/nearby?latitude=39.996&longitude=116.474&radius_km=2&limit=20"})
		case "scan":
			specs = append(specs, spec{name: name, method: http.MethodGet, path: "/api/v1/bikes/scan/" + cfg.bikeNo, auth: true})
		case "orders":
			specs = append(specs, spec{name: name, method: http.MethodGet, path: "/api/v1/users/" + state.uid + "/orders", auth: true})
		case "validate":
			specs = append(specs, spec{name: name, method: http.MethodPost, path: "/api/v1/operation/validate", body: `{"latitude":39.996,"longitude":116.474}`, auth: true})
		case "coupons":
			specs = append(specs, spec{name: name, method: http.MethodGet, path: "/api/v1/coupons"})
		case "ridecards":
			specs = append(specs, spec{name: name, method: http.MethodGet, path: "/api/v1/ride-cards"})
		case "track":
			specs = append(specs, spec{name: name, method: http.MethodGet, path: "/api/v1/locations/orders/" + state.orderID + "/track", auth: true})
		case "upload":
			specs = append(specs, spec{name: name, method: http.MethodPost, path: "/api/v1/locations", body: fmt.Sprintf(`{"order_id":%s,"latitude":39.996,"longitude":116.474}`, state.orderID), auth: true})
		case "admin-bikes":
			specs = append(specs, spec{name: name, method: http.MethodGet, path: "/api/v1/bikes?page_num=1&page_size=20", admin: true})
		default:
			fatal("unknown scenario %q (use mixed,login,nearby,scan,orders,validate,coupons,ridecards,track,upload,admin-bikes)", name)
		}
	}
	if len(specs) == 0 {
		fatal("no scenarios selected")
	}
	return specs
}

func worker(id int, rc runCtx) map[string]*stat {
	rng := rand.New(rand.NewSource(time.Now().UnixNano() + int64(id)))
	local := make(map[string]*stat)
	client := newClient(rc.cfg)
	defer client.CloseIdleConnections()
	for time.Now().Before(rc.deadline) {
		sp := rc.specs[rng.Intn(len(rc.specs))]
		st := local[sp.name]
		if st == nil {
			st = newStat(sp.name)
			local[sp.name] = st
		}
		ctx, cancel := context.WithTimeout(context.Background(), rc.cfg.timeout)
		req, err := http.NewRequestWithContext(ctx, sp.method, rc.cfg.base+sp.path, strings.NewReader(sp.body))
		if err != nil {
			cancel()
			st.Fail++
			st.Errors["build"]++
			continue
		}
		if sp.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if sp.auth {
			req.Header.Set("Authorization", "Bearer "+rc.token)
		}
		if sp.admin {
			req.Header.Set("Authorization", "Bearer "+rc.adminToken)
		}
		start := time.Now()
		resp, err := client.Do(req)
		st.Latencies = append(st.Latencies, time.Since(start).Microseconds())
		st.Total++
		if err != nil {
			st.Fail++
			st.Errors[errClass(err)]++
			if rc.cfg.debug && st.Fail <= 3 {
				fmt.Fprintf(os.Stderr, "[error] %s %s -> %v\n", sp.name, sp.path, err)
			}
			cancel()
			continue
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		cancel()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			st.Success++
		} else {
			st.Fail++
			st.Status[strconv.Itoa(resp.StatusCode)]++
			if rc.cfg.debug && st.Fail <= 3 {
				fmt.Fprintf(os.Stderr, "[error] %s %s -> HTTP %d\n", sp.name, sp.path, resp.StatusCode)
			}
		}
	}
	return local
}
