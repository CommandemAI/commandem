//go:build windows

package agents

import (
	"context"

	"github.com/CommandemAI/commandem/internal/process"
)

func ProcLstart(pid int) string { return process.StartTime(pid) }

func ProcLstartCtx(_ context.Context, pid int) string { return process.StartTime(pid) }
