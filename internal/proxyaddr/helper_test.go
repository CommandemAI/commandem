package proxyaddr

import "net/http"

type httptestRequest http.Request

func (r *httptestRequest) r() *http.Request { return (*http.Request)(r) }
