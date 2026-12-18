package finance

import "fmt"

// ExchangeTarget 是待勾清的借/入目标。
type ExchangeTarget struct {
	ID          int64
	Domain      string
	Direction   string
	Stance      *string
	ObjectType  string
	ObjectID    int64
	AmountCents int64
}

// ExchangeSource 是用于勾清的还记录。
type ExchangeSource struct {
	ID          int64
	Domain      string
	Direction   string
	Stance      *string
	ObjectType  string
	ObjectID    int64
	AmountCents int64
	Linked      bool
}

// SettlePlan 描述一次勾清动作中各来源实际核销的金额。
type SettlePlan struct {
	SourceID    int64
	AmountCents int64
	Capped      bool
}

// PlanSettlement 计算目标剩余与各来源的核销金额。
func PlanSettlement(targetRemaining int64, sources []ExchangeSource) ([]SettlePlan, error) {
	if targetRemaining <= 0 {
		return nil, fmt.Errorf("该记录已勾清")
	}
	remaining := targetRemaining
	plans := make([]SettlePlan, 0, len(sources))
	for _, src := range sources {
		if src.Linked {
			return nil, fmt.Errorf("该记录已勾清")
		}
		if src.AmountCents <= 0 {
			return nil, fmt.Errorf("勾清金额必须大于 0")
		}
		amount := src.AmountCents
		capped := false
		if amount > remaining {
			amount = remaining
			capped = true
		}
		plans = append(plans, SettlePlan{SourceID: src.ID, AmountCents: amount, Capped: capped})
		remaining -= amount
		if remaining == 0 {
			break
		}
	}
	return plans, nil
}

// ExchangeState 根据已核销金额计算目标勾清状态。
func ExchangeState(amountCents, settledCents int64, manual bool) string {
	if manual || settledCents >= amountCents {
		return "settled"
	}
	if settledCents > 0 {
		return "partial"
	}
	return "unsettled"
}

// IsExchangeTarget 判断账目是否为待勾清目标（借/入）。
func IsExchangeTarget(domain, direction string) bool {
	if domain == "loan" {
		return direction == "borrow"
	}
	if domain == "favor" {
		return direction == "favor_in"
	}
	return false
}

// IsExchangeSource 判断账目是否为勾清来源（还）。
func IsExchangeSource(domain, direction string) bool {
	if domain == "loan" {
		return direction == "return"
	}
	if domain == "favor" {
		return direction == "favor_return"
	}
	return false
}

// SameExchangeParty 判断两条记录是否为同一往来对象、同一立场。
func SameExchangeParty(target, source ExchangeTarget) bool {
	if target.Domain != source.Domain || target.ObjectType != source.ObjectType || target.ObjectID != source.ObjectID {
		return false
	}
	if target.Domain == "loan" {
		if target.Stance == nil || source.Stance == nil {
			return false
		}
		return *target.Stance == *source.Stance
	}
	return true
}
