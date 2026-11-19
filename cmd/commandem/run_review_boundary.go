package main

import "github.com/CommandemAI/commandem/internal/runreview"

func reviewState() (runreview.Snapshot, error) { return runreview.Read() }
