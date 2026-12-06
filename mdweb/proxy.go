package mdweb

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// The side-by-side proxy serves an external http(s) page from mdweb's own
// origin, so the lightbox can frame a site that forbids framing and can sync
// its scrolling. It is a read-only viewer: it sends no browser credentials
// upstream and passes no cookies back.
//
// A proxied response is served from mdweb's origin, so none of its scripts may
// run: every response carries proxyNoScriptCSP. The page is a static view.
// Turn the proxy off with settings.json "web.md.sideBySideProxy": false.
const (
	// proxyNoScriptCSP is added to every proxied response as its own policy,
	// so it holds whatever the upstream's policy allows (policies intersect).
	// It covers HTML, and SVG or XML opened directly in a tab.
	proxyNoScriptCSP = "script-src 'none'; object-src 'none'"
	// proxyTimeout bounds one upstream fetch, redirects and body included.
	proxyTimeout = 15 * time.Second
	// proxyMaxBody is the most upstream body the proxy passes on.
	proxyMaxBody = 20 << 20
	// proxyMaxRedirects is the most redirect hops the proxy follows.
	proxyMaxRedirects = 10
)

// proxyRequestHeaders are the only browser request headers sent upstream.
// Cookie, Authorization and Referer are never forwarded.
var proxyRequestHeaders = []string{"Accept", "Accept-Language", "User-Agent"}

// proxyDroppedResponseHeaders are upstream response headers the proxy does not
// pass on: hop-by-hop headers, cookies, frame blocking, and headers that would
// change the state of mdweb's own origin. Content-Security-Policy is rewritten
// instead (rewriteCSP), and Access-Control-* is dropped by prefix.
var proxyDroppedResponseHeaders = map[string]bool{
	"Connection": true, "Keep-Alive": true, "Proxy-Authenticate": true, "Proxy-Authorization": true,
	"Te": true, "Trailer": true, "Transfer-Encoding": true, "Upgrade": true,
	"Set-Cookie": true, "Set-Cookie2": true,
	"X-Frame-Options": true, "Content-Security-Policy": true, "Content-Security-Policy-Report-Only": true,
	"Strict-Transport-Security": true, "Clear-Site-Data": true, "Alt-Svc": true, "Service-Worker-Allowed": true,
}

var (
	proxyBaseTagRE  = regexp.MustCompile(`(?is)<base\b[^>]*\bhref\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)[^>]*>`)
	proxyHeadTagRE  = regexp.MustCompile(`(?is)<head\b[^>]*>`)
	proxyHTMLTagRE  = regexp.MustCompile(`(?is)<html\b[^>]*>`)
	proxyDoctypeRE  = regexp.MustCompile(`(?is)<!doctype\b[^>]*>`)
	proxyMetaCSPRE  = regexp.MustCompile(`(?is)<meta\b[^>]*\bhttp-equiv\s*=\s*["']?content-security-policy["']?[^>]*>`)
	proxyMetaAttrRE = regexp.MustCompile(`(?is)\bcontent\s*=\s*("[^"]*"|'[^']*')`)
)

// parseProxyTarget accepts only an absolute http or https URL with a host.
func parseProxyTarget(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid url: %w", err)
	}
	if err := checkProxyURL(u); err != nil {
		return nil, err
	}
	u.Fragment = ""
	return u, nil
}

func checkProxyURL(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("url must be an absolute http:// or https:// URL")
	}
	if u.Hostname() == "" {
		return errors.New("url has no host")
	}
	return nil
}

// proxyClient returns the upstream client: Config.ProxyClient (or a plain one)
// with the proxy's timeout and redirect rule. It never carries a cookie jar.
func (h *Handler) proxyClient() *http.Client {
	client := http.Client{}
	if h.cfg.ProxyClient != nil {
		client = *h.cfg.ProxyClient
	}
	client.Jar = nil
	if client.Timeout == 0 {
		client.Timeout = proxyTimeout
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > proxyMaxRedirects {
			return fmt.Errorf("stopped after %d redirects", proxyMaxRedirects)
		}
		return checkProxyURL(req.URL)
	}
	return &client
}

// handleProxy serves GET/HEAD <basePath>/proxy?url=<http(s) URL>.
func (h *Handler) handleProxy(w http.ResponseWriter, r *http.Request) {
	if h.cfg.DisableSideBySide || h.cfg.DisableSideBySideProxy {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// A proxied script must not become a service worker for mdweb's origin.
	if r.Header.Get("Service-Worker") != "" {
		http.Error(w, "service workers are not proxied", http.StatusForbidden)
		return
	}
	target, err := parseProxyTarget(r.URL.Query().Get("url"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	for _, name := range proxyRequestHeaders {
		if v := r.Header.Get(name); v != "" {
			req.Header.Set(name, v)
		}
	}
	resp, err := h.proxyClient().Do(req)
	if err != nil {
		status := http.StatusBadGateway
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			status = http.StatusGatewayTimeout
		}
		http.Error(w, "proxy: "+err.Error(), status)
		return
	}
	defer resp.Body.Close()
	final := resp.Request.URL

	out := w.Header()
	for name, values := range resp.Header {
		if proxyDroppedResponseHeaders[name] || strings.HasPrefix(name, "Access-Control-") {
			continue
		}
		out[name] = append([]string(nil), values...)
	}
	for _, policy := range resp.Header.Values("Content-Security-Policy") {
		for _, one := range strings.Split(policy, ",") {
			if rewritten := rewriteCSP(one, final, r.TLS == nil); rewritten != "" {
				out.Add("Content-Security-Policy", rewritten)
			}
		}
	}
	out.Add("Content-Security-Policy", proxyNoScriptCSP)
	out.Set("X-Md-Proxy-Final-Url", final.String())

	// Only an HTML body the proxy can read is rewritten. Go's transport has
	// already undone gzip; any other encoding passes through untouched.
	if !isHTMLContentType(resp.Header.Get("Content-Type")) || resp.Header.Get("Content-Encoding") != "" {
		w.WriteHeader(resp.StatusCode)
		if r.Method != http.MethodHead {
			_, _ = io.Copy(w, io.LimitReader(resp.Body, proxyMaxBody))
		}
		return
	}
	out.Del("Content-Length")
	out.Del("Etag")
	out.Del("Accept-Ranges")
	if r.Method == http.MethodHead {
		w.WriteHeader(resp.StatusCode)
		return
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, proxyMaxBody+1))
	if err != nil {
		http.Error(w, "proxy: "+err.Error(), http.StatusBadGateway)
		return
	}
	if len(body) > proxyMaxBody {
		http.Error(w, fmt.Sprintf("proxy: page is larger than %d MB", proxyMaxBody>>20), http.StatusBadGateway)
		return
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(rewriteProxiedHTML(body, final, r.TLS == nil))
}

func isHTMLContentType(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType = strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0])
	}
	return strings.EqualFold(mediaType, "text/html") || strings.EqualFold(mediaType, "application/xhtml+xml")
}

// rewriteCSP makes one upstream policy fit a page served from mdweb's origin
// inside a frame. It drops frame-ancestors (the frame block) and base-uri (it
// would refuse the injected <base>), drops upgrade-insecure-requests and
// block-all-mixed-content when mdweb itself is served over plain http, and
// points 'self' at the upstream origin so the site's own scripts, styles and
// images still load. Every other directive is kept.
func rewriteCSP(policy string, upstream *url.URL, servedInsecure bool) string {
	origin := upstream.Scheme + "://" + upstream.Host
	var kept []string
	for _, directive := range strings.Split(policy, ";") {
		fields := strings.Fields(directive)
		if len(fields) == 0 {
			continue
		}
		switch strings.ToLower(fields[0]) {
		case "frame-ancestors", "base-uri":
			continue
		case "upgrade-insecure-requests", "block-all-mixed-content":
			if servedInsecure {
				continue
			}
		}
		for i := 1; i < len(fields); i++ {
			if strings.EqualFold(fields[i], "'self'") {
				fields[i] = origin
			}
		}
		kept = append(kept, strings.Join(fields, " "))
	}
	return strings.Join(kept, "; ")
}

// rewriteProxiedHTML gives the page a <base href> of its upstream URL, so
// relative styles, images, scripts and links resolve against the site, and
// rewrites <meta http-equiv="Content-Security-Policy"> like the header. An
// existing <base> is kept; a relative one is resolved against the upstream.
// (A <meta> X-Frame-Options needs no handling: browsers ignore it.)
func rewriteProxiedHTML(body []byte, final *url.URL, servedInsecure bool) []byte {
	body = proxyMetaCSPRE.ReplaceAllFunc(body, func(tag []byte) []byte {
		return proxyMetaAttrRE.ReplaceAllFunc(tag, func(attr []byte) []byte {
			value := attr[bytes.IndexByte(attr, '=')+1:]
			value = bytes.TrimSpace(value)
			policy := html.UnescapeString(string(value[1 : len(value)-1]))
			return []byte(`content="` + html.EscapeString(rewriteCSP(policy, final, servedInsecure)) + `"`)
		})
	})

	if loc := proxyBaseTagRE.FindSubmatchIndex(body); loc != nil {
		raw := strings.Trim(string(body[loc[2]:loc[3]]), `"'`)
		ref, err := url.Parse(strings.TrimSpace(html.UnescapeString(raw)))
		if err != nil || ref.IsAbs() {
			return body
		}
		abs := `"` + html.EscapeString(final.ResolveReference(ref).String()) + `"`
		return bytes.Join([][]byte{body[:loc[2]], []byte(abs), body[loc[3]:]}, nil)
	}

	base := []byte(`<base href="` + html.EscapeString(final.String()) + `">`)
	at := 0
	for _, re := range []*regexp.Regexp{proxyHeadTagRE, proxyHTMLTagRE, proxyDoctypeRE} {
		if loc := re.FindIndex(body); loc != nil {
			at = loc[1]
			break
		}
	}
	return bytes.Join([][]byte{body[:at], base, body[at:]}, nil)
}
