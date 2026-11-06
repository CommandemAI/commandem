package agents

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
)

// ErrRunBudget marks a stop caused by a run's own budget cap (enqueue
// --max-budget-usd): the run's cumulative reported cost, across EVERY turn it
// takes (plan, execute, ESCALATE, resumes), reached the cap. Callers record
// the receipt reason "budget" for it, the same word autopilot uses.
var ErrRunBudget = errors.New("run budget exhausted")

// RunBudget is one run's cumulative cost ledger. It is carried in a context so
// every provider turn started under that context -- whichever code path starts
// it -- is charged to the same cap and handed only what remains. Cost is what
// the provider REPORTS. It FAILS CLOSED: once any turn's cost is unknown (the
// provider reported none, or the turn died before its result event: a stall
// kill, a timeout, a start failure) no further turn starts, because the true
// spend can no longer be bounded by the ledger. The bound is therefore the
// known spend plus at most one turn's remaining budget (claude's own
// per-turn --max-budget-usd still bounds the turn in flight).
type RunBudget struct {
	mu         sync.Mutex
	cap, spent float64
	unreported int
	onSpend    func(spent float64, unreported int)
}

// NewRunBudget starts a ledger at spent and unreported (a resumed run keeps
// what it already used and already knew). onSpend, when non-nil, is told the
// totals after every turn so the caller can persist them on the AgentRun.
func NewRunBudget(capUSD, spent float64, unreported int, onSpend func(float64, int)) *RunBudget {
	return &RunBudget{cap: capUSD, spent: spent, unreported: unreported, onSpend: onSpend}
}

type runBudgetKey struct{}

// WithRunBudget returns ctx carrying b.
func WithRunBudget(ctx context.Context, b *RunBudget) context.Context {
	return context.WithValue(ctx, runBudgetKey{}, b)
}

// RunBudgetFrom returns the ledger carried by ctx, or nil (no per-run cap:
// today's per-invocation backstop applies unchanged).
func RunBudgetFrom(ctx context.Context) *RunBudget {
	b, _ := ctx.Value(runBudgetKey{}).(*RunBudget)
	return b
}

// Spent and Cap report the ledger; Unreported counts turns that reported no cost.
func (b *RunBudget) Spent() float64 { b.mu.Lock(); defer b.mu.Unlock(); return b.spent }
func (b *RunBudget) Cap() float64   { return b.cap }
func (b *RunBudget) Unreported() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.unreported
}

// Reserve is called before a turn. It refuses (ErrRunBudget) when nothing
// remains; otherwise it returns what that turn may spend, never above the
// per-invocation backstop.
func (b *RunBudget) Reserve() (float64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.unreported > 0 {
		return 0, fmt.Errorf("%w: the spend could not be tracked (%d turn(s) reported no cost); $%.2f is known of the $%.2f run cap, so no further turn starts",
			ErrRunBudget, b.unreported, b.spent, b.cap)
	}
	rem := b.cap - b.spent
	if rem <= 0 {
		return 0, fmt.Errorf("%w: $%.2f of the $%.2f run cap is already spent, so no further turn starts", ErrRunBudget, b.spent, b.cap)
	}
	if backstop, err := strconv.ParseFloat(MaxBudgetUSD, 64); err == nil && rem > backstop {
		rem = backstop
	}
	return rem, nil
}

// zeroCostQuotaRefusal is minted only after a complete provider stream
// explicitly reports total_cost_usd=0 and a typed quota refusal. A missing
// cost, generic quota diagnostic, timeout, or start failure cannot mint it.
type zeroCostQuotaRefusal struct{ error }

func (e *zeroCostQuotaRefusal) Unwrap() error { return e.error }

// Settle charges a finished turn. A turn that fails after the cumulative cost
// reached the cap is reported as a budget stop (wrapping the original error).
func (b *RunBudget) Settle(cost float64, err error) error {
	b.mu.Lock()
	var zeroRefusal *zeroCostQuotaRefusal
	if cost > 0 {
		b.spent += cost
	} else if !errors.As(err, &zeroRefusal) {
		b.unreported++
	}
	spent, unreported := b.spent, b.unreported
	cb := b.onSpend
	b.mu.Unlock()
	if cb != nil {
		cb(spent, unreported)
	}
	if err != nil && !errors.Is(err, ErrRunBudget) && spent >= b.cap {
		// %w twice: the budget stop AND the original error stay inspectable, so
		// a quota error still reaches QuotaDetails and failover semantics hold.
		return fmt.Errorf("%w: $%.2f spent of the $%.2f run cap: %w", ErrRunBudget, spent, b.cap, err)
	}
	return err
}

// setMaxBudgetArg rewrites the --max-budget-usd value in a claude argv.
func setMaxBudgetArg(args []string, usd float64) {
	for i, a := range args {
		if a == "--max-budget-usd" && i+1 < len(args) {
			args[i+1] = strconv.FormatFloat(usd, 'f', 4, 64)
			return
		}
	}
}
