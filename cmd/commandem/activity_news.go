package main

import (
	"net/http"

	"github.com/spf13/cobra"
)

// The new mode is explicit: existing activity defaults/envelopes and fuzzy
// project selection are untouched. HTTP and CLI share the same synchronous
// read/projection and fixed safe failures, without creating an HTTP service.
func cmdActivityNews(cmd *cobra.Command, args []string) int {
	code := 0
	emit := func(status int, _ string, body []byte) {
		if status >= http.StatusBadRequest {
			code = 1
		}
		if _, err := cmd.OutOrStdout().Write(body); err != nil {
			code = 1
		}
	}
	limit := projectNewsDefaultLimit
	if cmd.Flags().Changed("limit") {
		limit, _ = cmd.Flags().GetInt("limit")
	}
	if len(args) != 1 || args[0] == "" || cmd.Flags().Changed("json") || limit < 1 || limit > projectNewsMaxLimit {
		projectNewsFailureTo(emit, http.StatusBadRequest, "", "invalid_request")
		return 1
	}
	serveProjectNews(cmd.Context(), args[0], limit, projectNewsRuntime{}, emit)
	return code
}
