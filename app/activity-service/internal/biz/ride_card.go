// Package biz 业务逻辑层：骑行卡领域模型与用例。
// 权益规则：每次骑行前 free_minutes 分钟免费，超出部分按 overtime_discount_pct 折收取（50=五折）；
// 与优惠券不可叠加（order-service 用券时不再调用本用例）。
package biz

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v2/log"

	"qingju-bike/pkg/errors"
	"qingju-bike/pkg/idgen"
)

// 用户骑行卡状态
const (
	UserRideCardStatusActive    int32 = 0 // 生效中
	UserRideCardStatusExhausted int32 = 1 // 次数用尽
	UserRideCardStatusExpired   int32 = 2 // 已过期
)

// 购卡单状态
const (
	CardOrderStatusPending   int32 = 0 // 待支付
	CardOrderStatusPaid      int32 = 1 // 已支付
	CardOrderStatusCancelled int32 = 2 // 已取消
)

// 产品状态
const (
	RideCardProductOnSale  int32 = 0 // 在售
	RideCardProductOffline int32 = 1 // 下架
)

// paymentBizTypeRideCard 购卡支付的业务类型（payment-service 据此路由支付成功回调）
const paymentBizTypeRideCard = "ride_card"

// RideCardProduct 骑行卡套餐
type RideCardProduct struct {
	ID                  int64
	Code                string // 唯一编码：monthly / weekly_count / single
	Title               string
	PriceCent           int64
	OriginalPriceCent   int64 // 划线原价（分），0 不展示
	ValidDays           int64 // 购买后有效天数
	RideCount           int64 // 可用骑行次数，0=有效期内不限次
	FreeMinutes         int64 // 每次骑行免费时长（分钟）
	OvertimeDiscountPct int64 // 超时费用折扣百分比，50=五折
	Description         string
	Tag                 string // 角标文案（如「推荐」），空不展示
	Status              int32
}

// UserRideCard 用户持有的骑行卡
type UserRideCard struct {
	ID          int64
	ProductID   int64
	UserID      int64
	CardOrderID int64
	RideCount   int64 // 总次数，0=不限次
	RemainCount int64 // 剩余次数（不限次卡与 RideCount 一致为 0）
	Status      int32
	StartAt     time.Time
	ExpireAt    time.Time
	Product     *RideCardProduct // 关联产品（含权益参数），查询时联表填充
}

// CardOrder 购卡单
type CardOrder struct {
	ID         int64
	UserID     int64
	ProductID  int64
	AmountCent int64
	Status     int32
	PaymentID  int64 // 关联支付单 ID（未创建时为 0）
	CreatedAt  time.Time
}

// CardBenefit 结算时骑行卡权益应用结果
type CardBenefit struct {
	Applied        bool
	UserRideCardID int64
	CardTitle      string
	DiscountCent   int64
}

// RideCardRepo 骑行卡数据访问接口
type RideCardRepo interface {
	ListProducts(ctx context.Context) ([]*RideCardProduct, error)
	FindProduct(ctx context.Context, id int64) (*RideCardProduct, error)
	// SaveProduct 新建套餐（运营管理）；UpdateProductStatus 上/下架（仅改状态列）
	SaveProduct(ctx context.Context, p *RideCardProduct) error
	UpdateProductStatus(ctx context.Context, id int64, status int32) error
	SaveCardOrder(ctx context.Context, o *CardOrder) error
	SetCardOrderPayment(ctx context.Context, id, paymentID int64) error
	FindCardOrder(ctx context.Context, id int64) (*CardOrder, error)
	// MarkCardOrderPaid CAS 置为已支付：WHERE id + status=待支付，false 表示已处理过（幂等）
	MarkCardOrderPaid(ctx context.Context, id, paymentID int64) (bool, error)
	SaveUserCard(ctx context.Context, c *UserRideCard) error
	// FindUserCardByCardOrder 按购卡单查卡（回调自愈：判断已支付购卡单是否已激活）；无卡返回 nil,nil
	FindUserCardByCardOrder(ctx context.Context, cardOrderID int64) (*UserRideCard, error)
	// ListActiveCardsWithProduct 用户生效中的持卡（status=生效 AND expire_at>now），联表带产品权益参数
	ListActiveCardsWithProduct(ctx context.Context, userID int64) ([]*UserRideCard, error)
	ListUserCardsWithProduct(ctx context.Context, userID int64) ([]*UserRideCard, error)
	// DecrRemainCount CAS 扣次：WHERE id + status=生效 + ride_count>0 + remain_count>0 + expire_at>now，
	// 扣到 0 时同步置为次数用尽；false 表示不满足条件（并发已扣完/已过期）
	DecrRemainCount(ctx context.Context, cardID int64) (bool, error)
}

// PaymentClient payment-service gRPC 客户端接口（data 层实现；nil 表示未配置，购卡不可用）
type PaymentClient interface {
	CreatePayment(ctx context.Context, orderID, userID int64, channel, bizType string, amountCent int64) (paymentID int64, payParams string, err error)
}

// RideCardUseCase 骑行卡用例
type RideCardUseCase struct {
	repo    RideCardRepo
	payment PaymentClient // 可为 nil（弱依赖：未配置时购卡直接报错）
	log     *log.Helper
}

// NewRideCardUseCase 构造骑行卡用例
func NewRideCardUseCase(repo RideCardRepo, payment PaymentClient, logger log.Logger) *RideCardUseCase {
	return &RideCardUseCase{
		repo:    repo,
		payment: payment,
		log:     log.NewHelper(log.With(logger, "module", "biz/ride-card")),
	}
}

// ListProducts 在售套餐列表
func (uc *RideCardUseCase) ListProducts(ctx context.Context) ([]*RideCardProduct, error) {
	products, err := uc.repo.ListProducts(ctx)
	if err != nil {
		return nil, errors.Internal("list ride card products: %v", err)
	}
	onSale := make([]*RideCardProduct, 0, len(products))
	for _, p := range products {
		if p.Status == RideCardProductOnSale {
			onSale = append(onSale, p)
		}
	}
	return onSale, nil
}

// Purchase 购买骑行卡：建购卡单（待支付）并经 payment-service 创建支付单。
// 返回购卡单与支付单 ID，前端凭 payment_id 走 mock/confirm 两段式支付。
func (uc *RideCardUseCase) Purchase(ctx context.Context, userID, productID int64) (*CardOrder, error) {
	if userID <= 0 || productID <= 0 {
		return nil, errors.BadRequest("user_id and product_id are required")
	}
	p, err := uc.repo.FindProduct(ctx, productID)
	if err != nil || p.Status != RideCardProductOnSale {
		return nil, errors.NotFound("ride card product %d not on sale", productID)
	}
	co := &CardOrder{
		ID:         idgen.Next(),
		UserID:     userID,
		ProductID:  p.ID,
		AmountCent: p.PriceCent,
		Status:     CardOrderStatusPending,
	}
	if err := uc.repo.SaveCardOrder(ctx, co); err != nil {
		return nil, errors.Internal("save card order: %v", err)
	}
	if uc.payment == nil {
		return nil, errors.Internal("payment service unavailable, cannot purchase ride card")
	}
	payID, _, err := uc.payment.CreatePayment(ctx, co.ID, userID, "mock", paymentBizTypeRideCard, co.AmountCent)
	if err != nil {
		return nil, errors.Internal("create payment for card order %d: %v", co.ID, err)
	}
	if err := uc.repo.SetCardOrderPayment(ctx, co.ID, payID); err != nil {
		return nil, errors.Internal("bind payment %d to card order %d: %v", payID, co.ID, err)
	}
	co.PaymentID = payID
	uc.log.WithContext(ctx).Infof("card order %d created (product=%d user=%d amount=%d payment=%d)",
		co.ID, p.ID, userID, co.AmountCent, payID)
	return co, nil
}

// ConfirmPaid 购卡支付成功回调（payment-service 经 gRPC 调用）：CAS 置购卡单为已支付后激活骑行卡。
// 幂等：购卡单已支付且卡已存在时返回 activated=false；
// 自愈：已支付但卡缺失（历史激活失败，如 SaveUserCard 报错）时补建卡，
// 配合 payment 侧回调补偿扫描（未确认则周期重发）形成闭环。
func (uc *RideCardUseCase) ConfirmPaid(ctx context.Context, cardOrderID, paymentID int64) (bool, error) {
	co, err := uc.repo.FindCardOrder(ctx, cardOrderID)
	if err != nil {
		return false, errors.NotFound("card order %d", cardOrderID)
	}
	if co.PaymentID != 0 && co.PaymentID != paymentID {
		return false, errors.BadRequest("card order %d payment mismatch: expect %d got %d", cardOrderID, co.PaymentID, paymentID)
	}
	if co.Status == CardOrderStatusPaid {
		existing, err := uc.repo.FindUserCardByCardOrder(ctx, cardOrderID)
		if err != nil {
			return false, errors.Internal("find card for order %d: %v", cardOrderID, err)
		}
		if existing != nil {
			uc.log.WithContext(ctx).Infof("card order %d already paid and activated, confirm idempotent", cardOrderID)
			return false, nil
		}
		// 已支付但卡缺失：补偿激活（历史激活失败的存量单由此自愈）
		uc.log.WithContext(ctx).Warnf("card order %d paid but card missing, re-activating as compensation", cardOrderID)
		return uc.activateCard(ctx, co)
	}
	ok, err := uc.repo.MarkCardOrderPaid(ctx, cardOrderID, paymentID)
	if err != nil {
		return false, errors.Internal("mark card order %d paid: %v", cardOrderID, err)
	}
	if !ok {
		uc.log.WithContext(ctx).Infof("card order %d paid by concurrent callback, idempotent", cardOrderID)
		// 并发方已完成 CAS，卡是否建成由对方负责；此处幂等返回
		return false, nil
	}
	return uc.activateCard(ctx, co)
}

// activateCard 按购卡单激活骑行卡（ConfirmPaid 的 CAS 成功与补偿自愈共用）
func (uc *RideCardUseCase) activateCard(ctx context.Context, co *CardOrder) (bool, error) {
	p, err := uc.repo.FindProduct(ctx, co.ProductID)
	if err != nil {
		return false, errors.Internal("find product %d for card order %d: %v", co.ProductID, co.ID, err)
	}
	now := time.Now()
	card := &UserRideCard{
		ID:          idgen.Next(),
		ProductID:   p.ID,
		UserID:      co.UserID,
		CardOrderID: co.ID,
		RideCount:   p.RideCount,
		RemainCount: p.RideCount,
		Status:      UserRideCardStatusActive,
		StartAt:     now,
		ExpireAt:    now.Add(time.Duration(p.ValidDays) * 24 * time.Hour),
		Product:     p,
	}
	if err := uc.repo.SaveUserCard(ctx, card); err != nil {
		return false, errors.Internal("activate ride card for order %d: %v", co.ID, err)
	}
	uc.log.WithContext(ctx).Infof("ride card %d activated for user %d (product=%s, expire=%s)",
		card.ID, co.UserID, p.Title, card.ExpireAt.Format(time.RFC3339))
	return true, nil
}

// CreateProduct 新建骑行卡套餐（运营管理，admin）
func (uc *RideCardUseCase) CreateProduct(ctx context.Context, p *RideCardProduct) (*RideCardProduct, error) {
	if p.Code == "" || p.Title == "" {
		return nil, errors.BadRequest("code and title are required")
	}
	if p.PriceCent <= 0 || p.ValidDays <= 0 {
		return nil, errors.BadRequest("price_cent and valid_days must be positive")
	}
	if p.FreeMinutes < 0 || p.OvertimeDiscountPct < 0 || p.OvertimeDiscountPct > 100 {
		return nil, errors.BadRequest("free_minutes must be >= 0 and overtime_discount_pct in [0,100]")
	}
	if p.RideCount < 0 {
		return nil, errors.BadRequest("ride_count must be >= 0 (0=unlimited)")
	}
	p.ID = idgen.Next()
	p.Status = RideCardProductOnSale
	if err := uc.repo.SaveProduct(ctx, p); err != nil {
		// code 唯一索引冲突 → 409 冲突；其余内部错误细节只进日志，不透给客户端
		if isDuplicateEntry(err) {
			return nil, errors.Conflict("ride card product code %q already exists", p.Code)
		}
		uc.log.WithContext(ctx).Errorf("save ride card product %s: %v", p.Code, err)
		return nil, errors.Internal("operation failed, try later")
	}
	uc.log.WithContext(ctx).Infof("ride card product %d created (code=%s price=%d free_minutes=%d)",
		p.ID, p.Code, p.PriceCent, p.FreeMinutes)
	return p, nil
}

// SetProductStatus 套餐上/下架（运营管理，admin）
func (uc *RideCardUseCase) SetProductStatus(ctx context.Context, productID int64, status int32) (*RideCardProduct, error) {
	if status != RideCardProductOnSale && status != RideCardProductOffline {
		return nil, errors.BadRequest("invalid product status: %d", status)
	}
	p, err := uc.repo.FindProduct(ctx, productID)
	if err != nil {
		return nil, errors.NotFound("ride card product %d", productID)
	}
	if err := uc.repo.UpdateProductStatus(ctx, productID, status); err != nil {
		return nil, errors.Internal("update product status: %v", err)
	}
	p.Status = status
	uc.log.WithContext(ctx).Infof("ride card product %d status -> %d", productID, status)
	return p, nil
}

// ListUserCards 用户持卡列表（已过期状态惰性计算展示，不改库）
func (uc *RideCardUseCase) ListUserCards(ctx context.Context, userID int64) ([]*UserRideCard, error) {
	cards, err := uc.repo.ListUserCardsWithProduct(ctx, userID)
	if err != nil {
		return nil, errors.Internal("list user ride cards: %v", err)
	}
	now := time.Now()
	for _, c := range cards {
		if c.Status == UserRideCardStatusActive && now.After(c.ExpireAt) {
			c.Status = UserRideCardStatusExpired
		}
	}
	return cards, nil
}

// ApplyBenefit 结算时应用骑行卡权益：按优先级选卡（有限次卡优先，剩余次数少者优先、先到期者优先），
// 计算抵扣并对有限次卡 CAS 扣次；扣次失败（并发用尽）尝试下一张卡。
// feeAt 为计费函数（输入骑行分钟数返回该时长费用），由调用方按订单档位计费参数构造；
// 免费时长节点费用 = feeAt(卡套餐的 FreeMinutes)，免费时长以卡套餐为唯一事实源。
func (uc *RideCardUseCase) ApplyBenefit(ctx context.Context, userID, orderID, minutes, feeCent int64, feeAt func(int64) int64) (*CardBenefit, error) {
	if feeAt == nil {
		return nil, errors.Internal("fee calculator is required")
	}
	cards, err := uc.repo.ListActiveCardsWithProduct(ctx, userID)
	if err != nil {
		return nil, errors.Internal("list active ride cards: %v", err)
	}
	sortCardsByPriority(cards)
	for _, c := range cards {
		p := c.Product
		if p == nil {
			continue
		}
		discount := cardDiscount(minutes, feeCent, feeAt, p.FreeMinutes, p.OvertimeDiscountPct)
		if c.RideCount > 0 { // 有限次卡需扣次，CAS 失败换下一张
			ok, err := uc.repo.DecrRemainCount(ctx, c.ID)
			if err != nil {
				return nil, errors.Internal("decr ride card %d count: %v", c.ID, err)
			}
			if !ok {
				continue
			}
		}
		uc.log.WithContext(ctx).Infof("ride card %d applied to order %d (user=%d, minutes=%d, discount=%d)",
			c.ID, orderID, userID, minutes, discount)
		return &CardBenefit{
			Applied:        true,
			UserRideCardID: c.ID,
			CardTitle:      p.Title,
			DiscountCent:   discount,
		}, nil
	}
	return &CardBenefit{Applied: false}, nil
}

// sortCardsByPriority 有限次卡优先，剩余次数少者优先、先到期者优先；不限次卡按先到期优先
func sortCardsByPriority(cards []*UserRideCard) {
	sort.Slice(cards, func(i, j int) bool {
		ci, cj := cards[i], cards[j]
		ciLimited, cjLimited := ci.RideCount > 0, cj.RideCount > 0
		if ciLimited != cjLimited {
			return ciLimited
		}
		if ciLimited && ci.RemainCount != cj.RemainCount {
			return ci.RemainCount < cj.RemainCount
		}
		return ci.ExpireAt.Before(cj.ExpireAt)
	})
}

// cardDiscount 计算骑行卡抵扣金额（分）：
// 骑行时长 ≤ 免费时长 → 全免（封顶计费金额）；
// 超时 → 应付 = 超出免费时长部分的费用 × pct/100（四舍五入到分），抵扣 = 计费 − 应付。
// feeAt(分钟) 返回该时长的无卡计费金额，免费节点费用 = feeAt(freeMinutes)。
func cardDiscount(minutes, feeCent int64, feeAt func(int64) int64, freeMinutes, overtimeDiscountPct int64) int64 {
	if minutes <= freeMinutes {
		return feeCent
	}
	overtime := feeCent - feeAt(freeMinutes)
	if overtime < 0 {
		overtime = 0
	}
	pay := (overtime*overtimeDiscountPct + 50) / 100 // 四舍五入到分
	discount := feeCent - pay
	if discount < 0 {
		discount = 0
	}
	if discount > feeCent {
		discount = feeCent
	}
	return discount
}

// isDuplicateEntry 判断 MySQL 唯一索引冲突（GORM 未开启 TranslateError，按驱动错误文本识别）
func isDuplicateEntry(err error) bool {
	return err != nil && strings.Contains(err.Error(), "Duplicate entry")
}
