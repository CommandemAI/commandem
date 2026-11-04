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
// the provider REPORTS; a turn that reports none (a non-Claude agent under a
// subscription) is counted as unreported and cannot be enforced.
type RunBudget struct {
	mu         sync.Mutex
	cap, spent float64
	unreported int
	onSpend    func(spent float64)
}

// NewRunBudget starts a ledger at spent (a resumed run keeps what it already
// used). onSpend, when non-nil, is told the new total after every turn so the
// caller can persist it on the AgentRun.
func NewRunBudget(capUSD, spent float64, onSpend func(float64)) *RunBudget {
	return &RunBudget{cap: capUSD, spent: spent, onSpend: onSpend}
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
	rem := b.cap - b.spent
	if rem <= 0 {
		return 0, fmt.Errorf("%w: $%.2f of the $%.2f run cap is already spent, so no further turn starts", ErrRunBudget, b.spent, b.cap)
	}
	if backstop, err := strconv.ParseFloat(MaxBudgetUSD, 64); err == nil && rem > backstop {
		rem = backstop
	}
	return rem, nil
}

// Settle charges a finished turn. A turn that fails after the cumulative cost
// reached the cap is reported as a budget stop (wrapping the original error).
func (b *RunBudget) Settle(cost float64, err error) error {
	b.mu.Lock()
	if cost > 0 {
		b.spent += cost
	} else {
		b.unreported++
	}
	spent := b.spent
	cb := b.onSpend
	b.mu.Unlock()
	if cb != nil {
		cb(spent)
	}
	if err != nil && !errors.Is(err, ErrRunBudget) && spent >= b.cap {
		return fmt.Errorf("%w: $%.2f spent of the $%.2f run cap (%v)", ErrRunBudget, spent, b.cap, err)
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
