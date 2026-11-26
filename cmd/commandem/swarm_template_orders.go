package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
	"github.com/CommandemAI/commandem/internal/teambrief"
)

// swarmTemplateOrdersView is the preview of one worker's Orders. It is set
// only when the team_briefs preference is on or preview (off leaves the
// preview byte-identical). Delivery says what a launch would do with it.
type swarmTemplateOrdersView struct {
	ID       string `json:"id,omitempty"`
	Text     string `json:"text,omitempty"`
	Delivery string `json:"delivery"`
	// Error is set when the Orders could not be rendered (an authored field is
	// over its cap); the worker then gets its task unchanged and the preview
	// says so. Nothing is truncated.
	Error string `json:"error,omitempty"`
}

// swarmTemplateBuildOrders renders worker idx's Orders (idx is -1 for a fan-out
// over projects) per the team_briefs preference. It returns the view (nil
// when off) and the text the worker is dispatched: the Orders when the mode is
// "on" and they rendered, else the task unchanged. The Orders carry the whole
// task (objective, then context), so the task is not repeated after them.
func swarmTemplateBuildOrders(p *swarmtemplate.Plan, idx int, task string, readOnly bool, verify string) (*swarmTemplateOrdersView, string) {
	prefs, _ := support.LoadPreferencesReadOnly()
	mode := prefs.TeamBriefsMode()
	if mode == "off" {
		return nil, task
	}
	src := "caps_verify"
	if idx >= 0 && idx < len(p.Workers) && p.Workers[idx].Verify != "" {
		src = "worker_verify"
	}
	b := p.Orders(idx, task, swarmtemplate.OrdersInput{ReadOnly: readOnly, Verify: verify, VerifySource: src})
	text, err := teambrief.Render(b, teambrief.RenderOptions{})
	if err != nil {
		var fe *teambrief.FieldError
		msg := err.Error()
		if errors.As(err, &fe) {
			msg = fe.Field + ": " + fe.Reason
		}
		return &swarmTemplateOrdersView{Delivery: "not sent: task sent unchanged", Error: msg}, task
	}
	id, _ := teambrief.TextID(text)
	v := &swarmTemplateOrdersView{ID: id, Text: text, Delivery: "preview only: not sent (team_briefs=preview)"}
	if mode == "on" {
		v.Delivery = "sent as the worker's first turn (team_briefs=on)"
		return v, text
	}
	return v, task
}

func swarmTemplatePrintOrders(w io.Writer, v swarmTemplatePreviewWorker) {
	o := v.Orders
	if o == nil {
		return
	}
	if o.Error != "" {
		fmt.Fprintf(w, "   orders: %s (%s)\n", o.Delivery, o.Error)
		return
	}
	fmt.Fprintf(w, "   orders %s: %s\n", o.ID, o.Delivery)
	for _, line := range strings.Split(strings.TrimRight(o.Text, "\n"), "\n") {
		fmt.Fprintf(w, "     | %s\n", line)
	}
}

// deliveredOrders is an Orders text that was sent as a worker's first turn.
type deliveredOrders struct {
	ID, Text string
}

// deliveredFrom returns the Orders that went out with the worker's task, or
// nil when the task was sent unchanged (preview, off, or a render error).
func deliveredFrom(v *swarmTemplateOrdersView, dispatched string) *deliveredOrders {
	if v == nil || v.Error != "" || v.Text == "" || dispatched != v.Text {
		return nil
	}
	return &deliveredOrders{ID: v.ID, Text: v.Text}
}

// saveDeliveredOrders stores d under <support>/team_briefs and returns the id
// to stamp on the worker. A failed save warns and returns "": the worker still
// gets its Orders, but no record claims a stored copy that is not there.
func saveDeliveredOrders(d *deliveredOrders, project string, now time.Time) string {
	id, err := ordersStore().Save(d.Text, project, "", now)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: orders %s not stored: %v\n", d.ID, err)
		return ""
	}
	return id
}

func ordersStore() *teambrief.Store {
	return teambrief.NewStore(filepath.Join(support.Dir(), "team_briefs"))
}
