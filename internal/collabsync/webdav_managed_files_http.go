package collabsync

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	webDAVHTTPRequestTimeout = 30 * time.Second
	webDAVHTTPMaxETagBytes   = 512
	webDAVHTTPMaxXMLDepth    = 8
	webDAVHTTPMaxXMLNodes    = (webDAVMaxResources + 1) * 24
)

// webDAVHTTP is limited to one existing, flat HTTPS collection. It creates no
// collections and never follows provider-supplied destinations or redirects.
type webDAVHTTP struct {
	collection *url.URL
	client     *http.Client
	credential CredentialReference
	resolve    WebDAVCredentialResolver
}

type webDAVResource struct {
	Name string
	ETag string
}

func newWebDAVHTTP(config WebDAVManagedFilesConfig) (*webDAVHTTP, error) {
	collection, err := url.Parse(config.Collection)
	if err != nil || !webDAVHTTPCanonicalCollection(config.Collection, collection) {
		return nil, webDAVFailure(FailurePermanent, "webdav_invalid_collection")
	}
	if config.ResolveCredential == nil || config.Credential.Reference == "" || config.Credential.Profile == "" || config.Credential.Profile != config.Connection.Profile {
		return nil, webDAVFailure(FailurePermanent, "webdav_invalid_credential_reference")
	}
	configuredClient := config.Client
	if configuredClient == nil {
		configuredClient = http.DefaultClient
	}
	client := *configuredClient
	client.Jar = nil // An explicitly reviewed Basic account cannot inherit cookies.
	if client.Timeout <= 0 || client.Timeout > webDAVHTTPRequestTimeout {
		client.Timeout = webDAVHTTPRequestTimeout
	}
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &webDAVHTTP{collection: collection, client: &client, credential: config.Credential, resolve: config.ResolveCredential}, nil
}

func webDAVHTTPCanonicalCollection(value string, parsed *url.URL) bool {
	if parsed == nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || parsed.RawFragment != "" || parsed.RawPath != "" || parsed.Opaque != "" {
		return false
	}
	if value != parsed.String() || strings.ContainsAny(value, "%\\") || parsed.Host != strings.ToLower(parsed.Host) || !strings.HasPrefix(parsed.Path, "/") || !strings.HasSuffix(parsed.Path, "/") || strings.Contains(parsed.Path, "//") || parsed.EscapedPath() != parsed.Path {
		return false
	}
	for _, part := range strings.Split(parsed.Path, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	return true
}

func validWebDAVName(name string) bool {
	const prefix, suffix = "webdav-", ".md"
	if len(name) != len(prefix)+64+len(suffix) || !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
		return false
	}
	for _, c := range name[len(prefix) : len(prefix)+64] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// A strong entity-tag is a single quoted opaque value, not a list or a weak
// validator. Quotes, controls, and whitespace inside the opaque value are
// excluded by the HTTP entity-tag grammar. This adapter additionally requires
// valid UTF-8 so JSON baseline persistence cannot replace opaque invalid bytes.
func validWebDAVETag(value string) bool {
	if len(value) < 2 || len(value) > webDAVHTTPMaxETagBytes || !utf8.ValidString(value) || value[0] != '"' || value[len(value)-1] != '"' {
		return false
	}
	for i := 1; i < len(value)-1; i++ {
		if value[i] < 0x21 || value[i] == '"' || value[i] == 0x7f {
			return false
		}
	}
	return true
}

func (h *webDAVHTTP) get(ctx context.Context, name string) ([]byte, string, bool, error) {
	if !validWebDAVName(name) {
		return nil, "", false, webDAVFailure(FailurePermanent, "webdav_invalid_name")
	}
	response, err := h.request(ctx, http.MethodGet, name, nil, "")
	if err != nil {
		return nil, "", false, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil, "", false, nil
	}
	if response.StatusCode != http.StatusOK {
		return nil, "", false, webDAVHTTPStatusFailure(response.StatusCode)
	}
	etag, err := webDAVHTTPResponseETag(response)
	if err != nil {
		return nil, "", false, err
	}
	raw, err := webDAVHTTPReadResponse(response)
	if err != nil {
		return nil, "", false, err
	}
	return raw, etag, true, nil
}

func (h *webDAVHTTP) put(ctx context.Context, name string, raw []byte, etag string) (string, error) {
	if !validWebDAVName(name) {
		return "", webDAVFailure(FailurePermanent, "webdav_invalid_name")
	}
	if len(raw) > webDAVMaxFileBytes {
		return "", webDAVFailure(FailurePermanent, "webdav_artifact_too_large")
	}
	if etag != "" && !validWebDAVETag(etag) {
		return "", webDAVFailure(FailurePermanent, "webdav_strong_etag_required")
	}
	response, err := h.request(ctx, http.MethodPut, name, raw, etag)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusCreated && response.StatusCode != http.StatusNoContent {
		return "", webDAVHTTPStatusFailure(response.StatusCode)
	}
	if _, err := webDAVHTTPReadResponse(response); err != nil {
		return "", err
	}
	return webDAVHTTPResponseETag(response)
}

func (h *webDAVHTTP) list(ctx context.Context) ([]webDAVResource, error) {
	const properties = `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop><d:getetag/><d:resourcetype/></d:prop></d:propfind>`
	response, err := h.request(ctx, "PROPFIND", "", []byte(properties), "")
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusMultiStatus {
		return nil, webDAVHTTPStatusFailure(response.StatusCode)
	}
	raw, err := webDAVHTTPReadResponse(response)
	if err != nil {
		return nil, err
	}
	return h.parseListing(raw)
}

func (h *webDAVHTTP) request(ctx context.Context, method, name string, body []byte, etag string) (*http.Response, error) {
	if h == nil || h.collection == nil || h.client == nil || h.resolve == nil {
		return nil, webDAVFailure(FailurePermanent, "webdav_transport_unavailable")
	}
	requestCtx, cancel := context.WithTimeout(ctx, webDAVHTTPRequestTimeout)
	credential, err := h.resolve(requestCtx, h.credential)
	if err != nil || credential.Username == "" || credential.Password == "" || strings.ContainsAny(credential.Username, ":\r\n") || strings.ContainsAny(credential.Password, "\r\n") {
		cancel()
		return nil, webDAVFailure(FailurePermanent, "webdav_credential_unavailable")
	}
	requestURL := *h.collection
	requestURL.Path += name
	request, err := http.NewRequestWithContext(requestCtx, method, requestURL.String(), bytes.NewReader(body))
	if err != nil {
		cancel()
		return nil, webDAVFailure(FailurePermanent, "webdav_invalid_request")
	}
	request.SetBasicAuth(credential.Username, credential.Password)
	if method == http.MethodPut {
		request.Header.Set("Content-Type", "text/markdown; charset=utf-8")
		if etag == "" {
			request.Header.Set("If-None-Match", "*")
		} else {
			request.Header.Set("If-Match", etag)
		}
	}
	if method == "PROPFIND" {
		request.Header.Set("Content-Type", "application/xml; charset=utf-8")
		request.Header.Set("Depth", "1")
	}
	response, err := h.client.Do(request)
	if err != nil {
		cancel()
		return nil, webDAVFailure(FailureTransient, "webdav_request_failed")
	}
	// The deadline must survive until the bounded response read finishes.
	response.Body = &webDAVHTTPResponseBody{ReadCloser: response.Body, cancel: cancel}
	return response, nil
}

type webDAVHTTPResponseBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (body *webDAVHTTPResponseBody) Close() error {
	defer body.cancel()
	return body.ReadCloser.Close()
}

func webDAVHTTPReadResponse(response *http.Response) ([]byte, error) {
	if response.ContentLength > webDAVMaxFileBytes {
		return nil, webDAVFailure(FailurePermanent, "webdav_response_too_large")
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, webDAVMaxFileBytes+1))
	if err != nil {
		return nil, webDAVFailure(FailureTransient, "webdav_response_read_failed")
	}
	if len(raw) > webDAVMaxFileBytes {
		return nil, webDAVFailure(FailurePermanent, "webdav_response_too_large")
	}
	return raw, nil
}

func webDAVHTTPResponseETag(response *http.Response) (string, error) {
	values := response.Header.Values("ETag")
	if len(values) != 1 || !validWebDAVETag(values[0]) {
		return "", webDAVFailure(FailurePermanent, "webdav_strong_etag_required")
	}
	return values[0], nil
}

func webDAVHTTPStatusFailure(status int) error {
	switch {
	case status == http.StatusUnauthorized:
		return webDAVFailure(FailurePermanent, "webdav_authentication_failed")
	case status == http.StatusForbidden:
		return webDAVFailure(FailurePermanent, "webdav_authorization_failed")
	case status == http.StatusPreconditionFailed:
		return webDAVFailure(FailurePermanent, "webdav_precondition_failed")
	case status == http.StatusTooManyRequests:
		return webDAVFailure(FailureRateLimit, "webdav_rate_limited")
	case status >= 500 && status <= 599:
		return webDAVFailure(FailureTransient, "webdav_server_unavailable")
	case status >= 300 && status <= 399:
		return webDAVFailure(FailurePermanent, "webdav_redirect_refused")
	default:
		return webDAVFailure(FailurePermanent, "webdav_unexpected_status")
	}
}

// A small explicit XML tree makes namespaced shape and duplicate members
// checkable. encoding/xml's struct decoder would silently discard a foreign
// response namespace or keep only the last duplicate href/property.
type webDAVHTTPXMLNode struct {
	name     xml.Name
	text     string
	children []*webDAVHTTPXMLNode
}

func webDAVHTTPParseXML(raw []byte) (*webDAVHTTPXMLNode, error) {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	var root *webDAVHTTPXMLNode
	nodes := 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			if root == nil {
				return nil, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
			}
			return root, nil
		}
		if err != nil {
			return nil, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
		}
		switch token := token.(type) {
		case xml.StartElement:
			if root != nil {
				return nil, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
			}
			root, err = webDAVHTTPReadXMLNode(decoder, token, 1, &nodes)
			if err != nil {
				return nil, err
			}
		case xml.CharData:
			if strings.TrimSpace(string(token)) != "" {
				return nil, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
			}
		case xml.ProcInst:
			if root != nil || token.Target != "xml" {
				return nil, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
			}
		case xml.Comment:
		default:
			return nil, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
		}
	}
}

func webDAVHTTPReadXMLNode(decoder *xml.Decoder, start xml.StartElement, depth int, nodes *int) (*webDAVHTTPXMLNode, error) {
	*nodes = *nodes + 1
	if depth > webDAVHTTPMaxXMLDepth || *nodes > webDAVHTTPMaxXMLNodes {
		return nil, webDAVFailure(FailurePermanent, "webdav_listing_too_complex")
	}
	node := &webDAVHTTPXMLNode{name: start.Name}
	var text strings.Builder
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
		}
		switch token := token.(type) {
		case xml.StartElement:
			child, err := webDAVHTTPReadXMLNode(decoder, token, depth+1, nodes)
			if err != nil {
				return nil, err
			}
			node.children = append(node.children, child)
		case xml.CharData:
			text.Write(token)
		case xml.EndElement:
			if token.Name != start.Name {
				return nil, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
			}
			node.text = text.String()
			return node, nil
		case xml.Comment:
		default:
			return nil, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
		}
	}
}

func webDAVHTTPDAVNode(node *webDAVHTTPXMLNode, local string) bool {
	return node.name.Space == "DAV:" && node.name.Local == local
}

func (h *webDAVHTTP) parseListing(raw []byte) ([]webDAVResource, error) {
	root, err := webDAVHTTPParseXML(raw)
	if err != nil {
		return nil, err
	}
	if !webDAVHTTPDAVNode(root, "multistatus") || strings.TrimSpace(root.text) != "" {
		return nil, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
	}
	if len(root.children) > webDAVMaxResources+1 {
		return nil, webDAVFailure(FailurePermanent, "webdav_resource_limit_exceeded")
	}
	resources := make([]webDAVResource, 0, len(root.children))
	seen := make(map[string]struct{}, len(root.children))
	for _, response := range root.children {
		href, etag, collection, err := webDAVHTTPReadListingResponse(response)
		if err != nil {
			return nil, err
		}
		name, canonicalPath, self, err := h.listingName(href)
		if err != nil {
			return nil, err
		}
		if _, duplicate := seen[canonicalPath]; duplicate {
			return nil, webDAVFailure(FailurePermanent, "webdav_duplicate_listing_identity")
		}
		seen[canonicalPath] = struct{}{}
		// Scope and duplicates are checked even for files outside the managed
		// filename format. Filtering first would conceal hostile destinations.
		if self || !validWebDAVName(name) {
			continue
		}
		if collection || strings.HasSuffix(canonicalPath, "/") {
			return nil, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
		}
		if !validWebDAVETag(etag) {
			return nil, webDAVFailure(FailurePermanent, "webdav_strong_etag_required")
		}
		if len(resources) == webDAVMaxResources {
			return nil, webDAVFailure(FailurePermanent, "webdav_resource_limit_exceeded")
		}
		resources = append(resources, webDAVResource{Name: name, ETag: etag})
	}
	return resources, nil
}

func (h *webDAVHTTP) listingName(href string) (string, string, bool, error) {
	parsed, err := url.Parse(href)
	if err != nil || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || parsed.RawFragment != "" || parsed.RawPath != "" || parsed.Opaque != "" || strings.ContainsAny(href, "%\\") || parsed.EscapedPath() != parsed.Path || parsed.String() != href {
		return "", "", false, webDAVFailure(FailurePermanent, "webdav_foreign_listing_href")
	}
	if parsed.IsAbs() {
		if parsed.Scheme != h.collection.Scheme || parsed.Host != h.collection.Host || parsed.String() != href {
			return "", "", false, webDAVFailure(FailurePermanent, "webdav_foreign_listing_href")
		}
	} else if parsed.Host != "" || !strings.HasPrefix(href, "/") {
		return "", "", false, webDAVFailure(FailurePermanent, "webdav_foreign_listing_href")
	}
	if parsed.Path == h.collection.Path {
		return "", parsed.Path, true, nil
	}
	if !strings.HasPrefix(parsed.Path, h.collection.Path) {
		return "", "", false, webDAVFailure(FailurePermanent, "webdav_foreign_listing_href")
	}
	name := strings.TrimSuffix(strings.TrimPrefix(parsed.Path, h.collection.Path), "/")
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return "", "", false, webDAVFailure(FailurePermanent, "webdav_foreign_listing_href")
	}
	return name, parsed.Path, false, nil
}

func webDAVHTTPReadListingResponse(response *webDAVHTTPXMLNode) (string, string, bool, error) {
	if !webDAVHTTPDAVNode(response, "response") || strings.TrimSpace(response.text) != "" {
		return "", "", false, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
	}
	href, etag := "", ""
	collection := false
	seenHref, seenStatus, seenETag, seenResourceType := false, false, false, false
	propstats := 0
	for _, child := range response.children {
		switch {
		case webDAVHTTPDAVNode(child, "href"):
			if seenHref || len(child.children) != 0 || strings.TrimSpace(child.text) == "" {
				return "", "", false, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
			}
			seenHref, href = true, strings.TrimSpace(child.text)
		case webDAVHTTPDAVNode(child, "status"):
			status, valid := webDAVHTTPXMLStatus(child)
			if seenStatus || !valid || status != http.StatusOK {
				return "", "", false, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
			}
			seenStatus = true
		case webDAVHTTPDAVNode(child, "propstat"):
			properties, status, err := webDAVHTTPReadPropstat(child)
			if err != nil {
				return "", "", false, err
			}
			propstats++
			for _, property := range properties {
				switch {
				case webDAVHTTPDAVNode(property, "getetag"):
					if len(property.children) != 0 {
						return "", "", false, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
					}
					if status == http.StatusOK {
						if seenETag {
							return "", "", false, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
						}
						seenETag, etag = true, strings.TrimSpace(property.text)
					}
				case webDAVHTTPDAVNode(property, "resourcetype"):
					if strings.TrimSpace(property.text) != "" || len(property.children) > 1 || len(property.children) == 1 && (!webDAVHTTPDAVNode(property.children[0], "collection") || len(property.children[0].children) != 0 || strings.TrimSpace(property.children[0].text) != "") {
						return "", "", false, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
					}
					if status == http.StatusOK {
						if seenResourceType {
							return "", "", false, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
						}
						seenResourceType, collection = true, len(property.children) == 1
					}
				default:
					return "", "", false, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
				}
			}
		default:
			return "", "", false, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
		}
	}
	if !seenHref || propstats == 0 && !seenStatus || propstats != 0 && seenStatus {
		return "", "", false, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
	}
	return href, etag, collection, nil
}

func webDAVHTTPReadPropstat(node *webDAVHTTPXMLNode) ([]*webDAVHTTPXMLNode, int, error) {
	if strings.TrimSpace(node.text) != "" {
		return nil, 0, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
	}
	var properties []*webDAVHTTPXMLNode
	status := 0
	seenProp, seenStatus := false, false
	for _, child := range node.children {
		switch {
		case webDAVHTTPDAVNode(child, "prop"):
			if seenProp || strings.TrimSpace(child.text) != "" {
				return nil, 0, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
			}
			seenProp, properties = true, child.children
			seen := map[xml.Name]struct{}{}
			for _, property := range properties {
				if _, duplicate := seen[property.name]; duplicate {
					return nil, 0, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
				}
				seen[property.name] = struct{}{}
			}
		case webDAVHTTPDAVNode(child, "status"):
			value, valid := webDAVHTTPXMLStatus(child)
			if seenStatus || !valid {
				return nil, 0, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
			}
			seenStatus, status = true, value
		default:
			return nil, 0, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
		}
	}
	if !seenProp || !seenStatus {
		return nil, 0, webDAVFailure(FailurePermanent, "webdav_invalid_listing")
	}
	return properties, status, nil
}

func webDAVHTTPXMLStatus(node *webDAVHTTPXMLNode) (int, bool) {
	if len(node.children) != 0 {
		return 0, false
	}
	parts := strings.Fields(node.text)
	if len(parts) < 2 || parts[0] != "HTTP/1.1" && parts[0] != "HTTP/1.0" && parts[0] != "HTTP/2" || len(parts[1]) != 3 {
		return 0, false
	}
	status, err := strconv.Atoi(parts[1])
	return status, err == nil && status >= 100 && status <= 599
}
