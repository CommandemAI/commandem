package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
)

// The shell acknowledges suspension before waiting for a VM and cannot return
// to build work until resume has passed the ordinary FIFO/resource admission.
// Pipes, unlike signals, provide an ordering barrier and fail closed if the
// runner disappears. The same lock descriptor remains inherited throughout.
type slotVMControl struct {
	requestsR, requestsW, repliesR, repliesW *os.File
	cancel                                   context.CancelFunc
	done                                     chan struct{}
}

func newSlotVMControl(held *buildslot.Held, request buildslot.Request, job *slotJob) (*slotVMControl, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	rr, rw, err := os.Pipe()
	if err != nil {
		r.Close()
		w.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &slotVMControl{r, w, rr, rw, cancel, make(chan struct{})}
	go func() {
		defer close(c.done)
		defer rw.Close()
		scan := bufio.NewScanner(r)
		for scan.Scan() {
			var err error
			switch scan.Text() {
			case "yield":
				err = held.Suspend()
				if err == nil {
					job.update(func(j *buildslot.Job) { j.Gate = "VM gate" })
				}
			case "resume":
				request.Resume = held
				_, err = buildslot.AcquireWith(ctx, request)
				if err == nil {
					job.update(func(j *buildslot.Job) { j.Gate, j.ResourceHold, j.Position = "", "", 0 })
				}
			default:
				err = fmt.Errorf("unknown VM slot control request")
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: VM slot admission failed at %s: %v\n", time.Now().Format(time.RFC3339), err)
				return
			}
			if _, err := fmt.Fprintln(rw, "ok"); err != nil {
				return
			}
		}
	}()
	return c, nil
}

func (c *slotVMControl) started() {
	_ = c.requestsW.Close()
	_ = c.repliesR.Close()
}

func (c *slotVMControl) close() {
	c.cancel()
	c.started()
	_ = c.requestsR.Close()
	<-c.done
}
