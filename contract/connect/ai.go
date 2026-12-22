package connect

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/whisk-run/contract/over"
)

type AI struct {
	SpendCap *SpendCap  `json:"spend_cap,omitempty"`
	Cost     []CostPart `json:"cost"`
	Free     []string   `json:"free,omitempty"`
}

type SpendCap struct {
	PerDay   float64 `json:"per_day,omitempty"`
	PerWeek  float64 `json:"per_week,omitempty"`
	PerMonth float64 `json:"per_month,omitempty"`
	Total    float64 `json:"total,omitempty"`
}

type CostPart struct {
	At            Pointers `json:"at"`
	USDPerMillion float64  `json:"usd_per_million,omitempty"`
	USDEach       float64  `json:"usd_each,omitempty"`
}

type Pointers []string

func (p *Pointers) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*p = Pointers{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return errors.New("a JSON pointer or a list of them")
	}
	*p = many
	return nil
}

const (
	PeriodDay   = "day"
	PeriodWeek  = "week"
	PeriodMonth = "month"
	PeriodTotal = "total"
)

var Periods = []string{PeriodDay, PeriodWeek, PeriodMonth, PeriodTotal}

const (
	MinCap          = 0.01
	MaxCap          = 1000000
	MaxCostParts    = 8
	MaxCostPointers = 4
	MaxPrice        = 1000000
)

func (s SpendCap) Caps() map[string]float64 {
	return maps.Collect(func(yield func(string, float64) bool) {
		for _, c := range []periodCap{{PeriodDay, s.PerDay}, {PeriodWeek, s.PerWeek}, {PeriodMonth, s.PerMonth}, {PeriodTotal, s.Total}} {
			if c.usd != 0 && !yield(c.period, c.usd) {
				return
			}
		}
	})
}

type periodCap struct {
	period string
	usd    float64
}

func Micros(usd float64) int64 { return int64(math.Round(usd * 1e6)) }

func USD(micros int64) float64 { return float64(micros) / 1e6 }

func IsAI(c Connection) bool { return c.AI != nil }

type CapProblem struct{ At, Message string }

func CapProblems(s SpendCap) []CapProblem {
	caps := s.Caps()
	if len(caps) == 0 {
		return []CapProblem{{Message: "name per_day, per_week, per_month or total in US dollars"}}
	}
	return slices.Collect(func(yield func(CapProblem) bool) {
		for _, p := range Periods {
			v, ok := caps[p]
			key := map[string]string{PeriodDay: "per_day", PeriodWeek: "per_week", PeriodMonth: "per_month", PeriodTotal: "total"}[p]
			if ok && (v < MinCap || v > MaxCap || math.IsNaN(v)) && !yield(CapProblem{At: "/" + key, Message: fmt.Sprintf("between %.2f and %.0f US dollars", MinCap, float64(MaxCap))}) {
				return
			}
		}
	})
}

func (a *AI) WithoutCap() *AI {
	if a == nil {
		return nil
	}
	return &AI{Cost: a.Cost, Free: a.Free}
}

func checkAI(c Connection, at urls) []Problem {
	a := c.AI
	if a == nil {
		return checkUndeclaredAI(at.host(c.URL))
	}
	names := over.Set(over.Map(c.Operations, func(o Operation) string { return strings.ToLower(o.Name) }))
	return slices.Concat(
		checkSpendCap(a.SpendCap),
		problemIf(len(a.Cost) == 0, "/ai/cost", "name where each answer says what it cost: token counts with usd_per_million, or a cost with usd_each (whisk skill, \"AI models\", lists each provider's)"),
		problemIf(len(a.Cost) > MaxCostParts, "/ai/cost", "at most %d parts", MaxCostParts),
		slices.Concat(over.MapAt(a.Cost, checkCostPart)...),
		slices.Concat(over.MapAt(a.Free, func(i int, f string) []Problem {
			return problemIf(!names[strings.ToLower(f)], fmt.Sprintf("/ai/free/%d", i), "%q is not one of the connection's operations", f)
		})...),
	)
}

func checkUndeclaredAI(host string) []Problem {
	return problemIf(AIHost(host), "/ai", "%s is an AI model's API, so this is an AI connection: add ai with its spend_cap and cost (whisk skill, \"AI models\")", host)
}

func checkSpendCap(limit *SpendCap) []Problem {
	if limit == nil {
		return nil
	}
	return over.Flat(CapProblems(*limit), func(p CapProblem) []Problem { return problem("/ai/spend_cap"+p.At, "%s", p.Message) })
}

func checkCostPart(i int, part CostPart) []Problem {
	p := fmt.Sprintf("/ai/cost/%d", i)
	prices := []float64{part.USDPerMillion, part.USDEach}
	priced := len(over.Keep(prices, func(v float64) bool { return v != 0 }))
	return slices.Concat(
		problemIf(len(part.At) == 0 || len(part.At) > MaxCostPointers, p+"/at", "1 to %d JSON pointers into the answer, such as /usage/prompt_tokens", MaxCostPointers),
		slices.Concat(over.MapAt(part.At, func(j int, ptr string) []Problem {
			return checkPointer(fmt.Sprintf("%s/at/%d", p, j), ptr)
		})...),
		over.Flat(prices, func(v float64) []Problem {
			return problemIf(v < 0 || v > MaxPrice || math.IsNaN(v), p, "a price is above 0 and at most %d US dollars", MaxPrice)
		}),
		problemIf(priced != 1, p, "exactly one price: usd_per_million for tokens, or usd_each"),
	)
}

var aiHosts = map[string]bool{
	"api.openai.com": true, "api.anthropic.com": true, "generativelanguage.googleapis.com": true,
	"aiplatform.googleapis.com": true, "openrouter.ai": true, "api.mistral.ai": true,
	"api.groq.com": true, "api.x.ai": true, "api.deepseek.com": true, "api.together.xyz": true,
	"api.fireworks.ai": true, "api.perplexity.ai": true, "api.cohere.com": true, "api.cohere.ai": true,
}

func AIHost(host string) bool {
	name := strings.ToLower(strings.TrimSuffix(host, "."))
	return aiHosts[name] || strings.HasSuffix(name, ".openai.azure.com") || strings.HasSuffix(name, "-aiplatform.googleapis.com")
}

func (a AI) IsFree(operation string) bool {
	for _, f := range a.Free {
		if strings.EqualFold(f, operation) {
			return true
		}
	}
	return false
}

func (a AI) Price(values map[int]float64) (micros int64, found bool) {
	counted := over.MapAt(a.Cost, func(i int, part CostPart) measured {
		v, ok := values[i]
		return measured{part, v, ok}
	})
	total := over.Fold(counted, 0.0, addPrice)
	counts := slices.ContainsFunc(counted, func(m measured) bool { return m.found })
	if total > math.MaxInt64/2 {
		return math.MaxInt64 / 2, counts
	}
	return int64(math.Ceil(total - 1e-9)), counts
}

type measured struct {
	part  CostPart
	value float64
	found bool
}

func addPrice(total float64, m measured) float64 {
	v := m.value
	if !m.found || v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return total
	}
	return total + (v*m.part.USDPerMillion + v*m.part.USDEach*1e6)
}

type AISummary struct {
	Caps  map[string]float64 `json:"caps"`
	Parts []AIPart           `json:"parts"`
	Free  []string           `json:"free"`
}

type AIPart struct {
	At            []string `json:"at"`
	USDPerMillion float64  `json:"usd_per_million,omitempty"`
	USDEach       float64  `json:"usd_each,omitempty"`
}

func describeAI(a *AI) *AISummary {
	if a == nil {
		return nil
	}
	return &AISummary{Caps: describeCaps(a.SpendCap), Parts: over.Map(a.Cost, describeCostPart), Free: append([]string{}, a.Free...)}
}

func describeCaps(limit *SpendCap) map[string]float64 {
	if limit == nil {
		return map[string]float64{}
	}
	return limit.Caps()
}

func describeCostPart(p CostPart) AIPart {
	return AIPart{At: append([]string{}, p.At...), USDPerMillion: p.USDPerMillion, USDEach: p.USDEach}
}

type meterTarget struct{ part, rank int }

func targets(a AI) map[string][]meterTarget {
	placed := slices.Concat(over.MapAt(a.Cost, partTargets)...)
	return over.Table(placed, func(k keyedTarget) (string, []meterTarget) {
		same := over.Keep(placed, func(o keyedTarget) bool { return o.key == k.key })
		return k.key, over.Map(same, func(o keyedTarget) meterTarget { return o.target })
	})
}

type keyedTarget struct {
	key    string
	target meterTarget
}

func partTargets(i int, part CostPart) []keyedTarget {
	return slices.Concat(over.MapAt(part.At, func(r int, p string) []keyedTarget {
		toks, err := pointer(p)
		if err != nil {
			return nil
		}
		return []keyedTarget{{strings.Join(toks, "\x00"), meterTarget{i, r}}}
	})...)
}

func numberOf(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case float64:
		return n, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	}
	return 0, false
}

func (a AI) Unreadable(operation, method string, status int, found, complete bool) bool {
	return !found && complete && status/100 == 2 && method != "GET" && method != "HEAD" && !a.IsFree(operation)
}
