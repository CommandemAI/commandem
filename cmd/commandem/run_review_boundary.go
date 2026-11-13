package main

import "github.com/Scarcrux/commandem/internal/runreview"

func reviewState() (runreview.Snapshot, error) { return runreview.Read() }
