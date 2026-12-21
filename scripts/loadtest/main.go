// 青桔单车轻量 HTTP 压测器（仅依赖标准库）。
//
// 凭证通过环境变量注入，避免写入源码或命令行历史：
//
//	QINGJU_TEST_PHONE / QINGJU_TEST_PASSWORD   普通用户（登录及其余鉴权场景）
//	QINGJU_ADMIN_PHONE / QINGJU_ADMIN_PASSWORD 管理员（admin-bikes 场景）
//
// 示例：
//
//	go run ./scripts/loadtest -scenarios mixed -concurrency 50 -duration 30s \
//	    -out .notes/loadtest-mixed-50.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "loadtest: "+format+"\n", args...)
	os.Exit(1)
}

func main() {
	base := flag.String("base", "http://127.0.0.1:8088", "gateway base URL")
	authBase := flag.String("auth-base", "", "base URL for login (defaults to base)")
	scenarioFlag := flag.String("scenarios", "mixed", "comma-separated scenarios")
	concurrency := flag.Int("concurrency", 10, "concurrent workers")
	duration := flag.Duration("duration", 30*time.Second, "test duration")
	timeout := flag.Duration("timeout", 5*time.Second, "per-request timeout")
	bikeNo := flag.String("bike", "QJ0001", "bike_no for scan")
	orderID := flag.String("order-id", "", "order id for track/upload")
	out := flag.String("out", "", "write JSON report to this path")
	keepAlive := flag.Bool("keepalive", true, "reuse HTTP connections")
	debug := flag.Bool("debug", false, "print first errors per scenario")
	flag.Parse()

	if *concurrency <= 0 || *duration <= 0 {
		fatal("concurrency and duration must be positive")
	}
	var names []string
	for _, n := range strings.Split(*scenarioFlag, ",") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	phone := os.Getenv("QINGJU_TEST_PHONE")
	password := os.Getenv("QINGJU_TEST_PASSWORD")
	adminPhone := os.Getenv("QINGJU_ADMIN_PHONE")
	adminPassword := os.Getenv("QINGJU_ADMIN_PASSWORD")
	needUser, needAdmin, needOrder := false, false, false
	for _, n := range names {
		switch n {
		case "mixed", "login", "scan", "orders", "validate", "track", "upload":
			needUser = true
		case "admin-bikes":
			needAdmin = true
		}
		if n == "track" || n == "upload" {
			needOrder = true
		}
	}
	if needUser && (phone == "" || password == "") {
		fatal("set QINGJU_TEST_PHONE / QINGJU_TEST_PASSWORD for auth scenarios")
	}
	if needAdmin && (adminPhone == "" || adminPassword == "") {
		fatal("set QINGJU_ADMIN_PHONE / QINGJU_ADMIN_PASSWORD for admin-bikes")
	}
	if needOrder && *orderID == "" {
		fatal("set -order-id for track/upload scenarios")
	}

	loginBase := *authBase
	if loginBase == "" {
		loginBase = *base
	}
	cfg := clientConfig{base: *base, authBase: loginBase, phone: phone, password: password,
		adminPhone: adminPhone, adminPassword: adminPassword, bikeNo: *bikeNo,
		concurrency: *concurrency, timeout: *timeout, keepAlive: *keepAlive, debug: *debug}
	loginClient := newClient(cfg)
	defer loginClient.CloseIdleConnections()
	token, uid := "", ""
	if needUser {
		token, uid = login(cfg, phone, password, loginClient)
	}
	adminToken := ""
	if needAdmin {
		adminToken, _ = login(cfg, adminPhone, adminPassword, loginClient)
	}
	specs := buildSpecs(cfg, runState{names: names, uid: uid, orderID: *orderID})
	started := time.Now()
	deadline := started.Add(*duration)
	var wg sync.WaitGroup
	partials := make([]map[string]*stat, *concurrency)
	for i := 0; i < *concurrency; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			partials[id] = worker(id, runCtx{cfg: cfg, specs: specs, token: token,
				adminToken: adminToken, deadline: deadline})
		}(i)
	}
	wg.Wait()
	elapsed := time.Since(started)

	all := map[string]*stat{}
	overall := newStat("overall")
	for _, part := range partials {
		for name, src := range part {
			dst := all[name]
			if dst == nil {
				dst = newStat(name)
				all[name] = dst
			}
			merge(dst, src)
			merge(overall, src)
		}
	}
	finalize(overall, elapsed)
	per := make([]*stat, 0, len(all))
	for _, s := range all {
		finalize(s, elapsed)
		per = append(per, s)
	}
	sort.Slice(per, func(i, j int) bool { return per[i].Scenario < per[j].Scenario })

	rep := &report{Base: *base, Scenarios: names, Concurrency: *concurrency,
		Duration: elapsed.String(), StartedAt: started.Format(time.RFC3339),
		Overall: overall, PerScenario: per}
	data, _ := json.MarshalIndent(rep, "", "  ")
	if *out != "" {
		if err := os.WriteFile(*out, append(data, '\n'), 0o644); err != nil {
			fatal("write report: %v", err)
		}
	}
	fmt.Printf("=== loadtest base=%s scenarios=%v concurrency=%d duration=%s ===\n", *base, names, *concurrency, elapsed.Round(time.Millisecond))
	fmt.Printf("OVERALL req=%d ok=%d fail=%d rps=%.1f p50=%.1fms p95=%.1fms p99=%.1fms max=%.1fms\n",
		overall.Total, overall.Success, overall.Fail, overall.RPS, overall.P50MS, overall.P95MS, overall.P99MS, overall.MaxMS)
	for _, s := range per {
		fmt.Printf("  %-12s req=%-7d ok=%-7d fail=%-6d rps=%-8.1f p50=%-8.1f p95=%-8.1f p99=%-8.1f max=%.1fms\n",
			s.Scenario, s.Total, s.Success, s.Fail, s.RPS, s.P50MS, s.P95MS, s.P99MS, s.MaxMS)
	}
	fmt.Printf("status=%v errors=%v\n", overall.Status, overall.Errors)
	if *out != "" {
		fmt.Printf("report=%s\n", *out)
	}
}

func merge(dst, src *stat) {
	dst.Total += src.Total
	dst.Success += src.Success
	dst.Fail += src.Fail
	dst.Latencies = append(dst.Latencies, src.Latencies...)
	for k, v := range src.Status {
		dst.Status[k] += v
	}
	for k, v := range src.Errors {
		dst.Errors[k] += v
	}
}
