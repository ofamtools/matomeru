package mdweb

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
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
// upstream and passes no cookies back. Upstream headers can be configured
// independently for each host.
//
// A proxied page's scripts run, but never with mdweb's origin: every response
// carries proxySandboxCSP, which gives the page an opaque origin. It cannot
// read mdweb's pages or /api/*, in a frame or opened directly in a tab. The
// lightbox syncs its scrolling through the injected ProxyShimJS instead.
// Turn the proxy off with settings.json "web.md.sideBySideProxy": false.
const (
	// proxySandboxCSP is added to every proxied response as its own policy,
	// so it holds whatever the upstream's policy says (policies intersect).
	// It has no allow-same-origin. side_by_side.js sets the same sandbox on
	// the frame.
	proxySandboxCSP = "sandbox allow-scripts allow-forms allow-popups"
	// proxyTimeout bounds one upstream fetch, redirects and body included.
	proxyTimeout = 15 * time.Second
	// proxyMaxBody is the most upstream body the proxy passes on.
	proxyMaxBody = 20 << 20
	// proxyMaxRedirects is the most redirect hops the proxy follows.
	proxyMaxRedirects = 10
)

// proxyRequestHeaders are the only browser request headers sent upstream.
// Cookie, Authorization and Referer from the browser are never forwarded.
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

// ProxyShimJS is the script injected into proxied HTML: scroll sync over
// postMessage and link handling (assets/proxy_shim.js).
//
//go:embed assets/proxy_shim.js
var ProxyShimJS []byte

// proxyShimHash is the CSP source that allows exactly ProxyShimJS inline.
var proxyShimHash = func() string {
	sum := sha256.Sum256(ProxyShimJS)
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}()

var (
	proxyBaseTagRE     = regexp.MustCompile(`(?is)<base\b[^>]*\bhref\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)[^>]*>`)
	proxyHeadTagRE     = regexp.MustCompile(`(?is)<head\b[^>]*>`)
	proxyHTMLTagRE     = regexp.MustCompile(`(?is)<html\b[^>]*>`)
	proxyDoctypeRE     = regexp.MustCompile(`(?is)<!doctype\b[^>]*>`)
	proxyMetaCSPRE     = regexp.MustCompile(`(?is)<meta\b[^>]*\bhttp-equiv\s*=\s*["']?content-security-policy["']?[^>]*>`)
	proxyMetaAttrRE    = regexp.MustCompile(`(?is)\bcontent\s*=\s*("[^"]*"|'[^']*')`)
	proxyLinkTagRE     = regexp.MustCompile(`(?is)<link(?:\s[^>]*|/?)>`)
	proxyImgTagRE      = regexp.MustCompile(`(?is)<img(?:\s[^>]*|/?)>`)
	proxyScriptTagRE   = regexp.MustCompile(`(?is)<script(?:\s[^>]*|/?)>`)
	proxyCrossOriginRE = regexp.MustCompile(`(?is)\s+\bcrossorigin(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+))?`)
	proxyIntegrityRE   = regexp.MustCompile(`(?is)\s+\bintegrity\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)`)
	proxyTypeModuleRE  = regexp.MustCompile(`(?is)\btype\s*=\s*(?:"module"|'module'|module(?:\s|>))`)
	proxyRelModPreRE   = regexp.MustCompile(`(?is)\brel\s*=\s*(?:"[^"]*\bmodulepreload\b[^"]*"|'[^']*\bmodulepreload\b[^']*'|modulepreload(?:\s|>))`)
	proxySrcAttrRE     = regexp.MustCompile(`(?is)\s+src\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
	proxyHrefAttrRE    = regexp.MustCompile(`(?is)\s+href\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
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
func (h *Handler) proxyClient(initial *http.Request, rules map[string]map[string]string) *http.Client {
	client := http.Client{}
	if h.cfg.ProxyClient != nil {
		client = *h.cfg.ProxyClient
	}
	client.Jar = nil
	if client.Timeout == 0 {
		client.Timeout = proxyTimeout
	}
	forwarded := initial.Header.Clone()
	injected := make(map[string]struct{})
	apply := func(req *http.Request) {
		// net/http can copy the initial headers onto each redirect. Remember
		// every injected key so even earlier hops' values are cleared.
		for name := range injected {
			req.Header.Del(name)
			if values := forwarded[name]; len(values) != 0 {
				req.Header[name] = values
			}
		}
		for name, values := range proxyHeadersForHost(rules, req.URL.Hostname()) {
			req.Header[name] = values
			injected[name] = struct{}{}
		}
	}
	apply(initial)
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > proxyMaxRedirects {
			return fmt.Errorf("stopped after %d redirects", proxyMaxRedirects)
		}
		if err := checkProxyURL(req.URL); err != nil {
			return err
		}
		apply(req)
		return nil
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
	req, err := proxyUpstreamRequest(r, target)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	rules := h.activeProxyHeaders()
	resp, err := h.proxyClient(req, rules).Do(req)
	if err != nil {
		writeProxyFetchError(w, err)
		return
	}
	defer resp.Body.Close()
	h.writeProxyResponse(w, r, resp, rules)
}

func proxyUpstreamRequest(r *http.Request, target *url.URL) (*http.Request, error) {
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), nil)
	if err != nil {
		return nil, err
	}
	for _, name := range proxyRequestHeaders {
		if v := r.Header.Get(name); v != "" {
			req.Header.Set(name, v)
		}
	}
	return req, nil
}

func writeProxyFetchError(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		status = http.StatusGatewayTimeout
	}
	http.Error(w, "proxy: "+err.Error(), status)
}

func writeProxyResponseHeaders(out http.Header, resp *http.Response, servedInsecure bool, proxyOrigin, assetEndpoint string) {
	final := resp.Request.URL
	for name, values := range resp.Header {
		if proxyDroppedResponseHeaders[name] || strings.HasPrefix(name, "Access-Control-") {
			continue
		}
		out[name] = append([]string(nil), values...)
	}
	for _, policy := range resp.Header.Values("Content-Security-Policy") {
		for _, one := range strings.Split(policy, ",") {
			if rewritten := rewriteCSP(one, final, servedInsecure, proxyOrigin, assetEndpoint); rewritten != "" {
				out.Add("Content-Security-Policy", rewritten)
			}
		}
	}
	out.Add("Content-Security-Policy", proxySandboxCSP)
	out.Set("X-Md-Proxy-Final-Url", final.String())
}

func (h *Handler) writeProxyResponse(w http.ResponseWriter, r *http.Request, resp *http.Response, rules map[string]map[string]string) {
	final := resp.Request.URL
	proxyOrigin, proxyEndpoint := proxySelfURLs(r, h.basePath)
	// Only an HTML body the proxy can read is rewritten. Go's transport has
	// already undone gzip; any other encoding passes through untouched.
	rewriteHTML := isHTMLContentType(resp.Header.Get("Content-Type")) && resp.Header.Get("Content-Encoding") == ""
	assetEndpoint := ""
	if rewriteHTML && proxyHeadersForHost(rules, final.Hostname()) != nil {
		assetEndpoint = proxyEndpoint
	} else {
		rules = nil
	}
	out := w.Header()
	writeProxyResponseHeaders(out, resp, r.TLS == nil, proxyOrigin, assetEndpoint)
	// Non-HTML assets (ES modules, CSS, fonts) get ACAO: * so opaque-origin
	// proxied frames can load them; /md/view and /md/api/* never send ACAO.
	if !rewriteHTML {
		out.Set("Access-Control-Allow-Origin", "*")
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
	_, _ = w.Write(rewriteProxiedHTML(body, final, r.TLS == nil, proxyOrigin, proxyEndpoint, rules))
}

func proxySelfURLs(r *http.Request, basePath string) (origin, endpoint string) {
	path := basePath + "/proxy"
	if r == nil || r.Host == "" {
		return "", path
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	origin = scheme + "://" + r.Host
	return origin, origin + path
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
// block-all-mixed-content when mdweb itself is served over plain http, points
// 'self' at the upstream origin so the site's own scripts, styles and images
// still load, and allows the injected shim by its hash (allowProxyShim). Every
// other directive is kept.
func rewriteCSP(policy string, upstream *url.URL, servedInsecure bool, proxyOrigin, assetEndpoint string) string {
	origin := upstream.Scheme + "://" + upstream.Host
	var kept [][]string
	for _, directive := range strings.Split(policy, ";") {
		fields := strings.Fields(directive)
		if len(fields) == 0 {
			continue
		}
		fields[0] = strings.ToLower(fields[0])
		switch fields[0] {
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
		if proxyOrigin != "" && (fields[0] == "script-src" || fields[0] == "script-src-elem") {
			fields = appendUnique(fields, proxyOrigin)
		}
		kept = append(kept, fields)
	}
	kept = allowProxyAssetSources(kept, assetEndpoint)
	kept = allowProxyShim(kept)
	out := make([]string, len(kept))
	for i, fields := range kept {
		out[i] = strings.Join(fields, " ")
	}
	return strings.Join(out, "; ")
}

func appendUnique(slice []string, v string) []string {
	for _, s := range slice[1:] {
		if s == v || s == "*" {
			return slice
		}
	}
	return append(slice, v)
}

// Keep default-src and style-src in place for other resource types. Add the
// proxy endpoint only to the policies that govern the rewritten asset tags.
func allowProxyAssetSources(directives [][]string, endpoint string) [][]string {
	if endpoint == "" {
		return directives
	}
	for _, names := range [][]string{
		{"style-src-elem", "style-src", "default-src"},
		{"img-src", "default-src"},
	} {
		for _, name := range names {
			if at := proxyDirectiveIndex(directives, name); at >= 0 {
				directives = allowProxyAssetSource(directives, at, names[0], endpoint)
				break
			}
		}
	}
	// An explicit script policy already allows the proxy origin for modules.
	if proxyDirectiveIndex(directives, "script-src-elem") < 0 && proxyDirectiveIndex(directives, "script-src") < 0 {
		if at := proxyDirectiveIndex(directives, "default-src"); at >= 0 {
			directives = allowProxyAssetSource(directives, at, "script-src-elem", endpoint)
		}
	}
	return directives
}

func allowProxyAssetSource(directives [][]string, at int, name, endpoint string) [][]string {
	fields := directives[at]
	if len(fields) == 1 || (len(fields) == 2 && strings.EqualFold(fields[1], "'none'")) {
		return directives
	}
	sources := append([]string{name}, fields[1:]...)
	withProxy := appendUnique(sources, endpoint)
	if len(withProxy) == len(sources) {
		return directives
	}
	if fields[0] == name {
		directives[at] = withProxy
		return directives
	}
	return append(directives, withProxy)
}

func proxyDirectiveIndex(directives [][]string, name string) int {
	for i, fields := range directives {
		if fields[0] == name {
			return i
		}
	}
	return -1
}

// allowProxyShim adds proxyShimHash to the directive that governs inline
// scripts: script-src-elem, else script-src, else a new script-src copied
// from default-src. A directive that already allows every inline script
// ('unsafe-inline' with no nonce or hash) is left alone, because a hash beside
// it would switch 'unsafe-inline' off for the page's own scripts.
func allowProxyShim(directives [][]string) [][]string {
	at, fromDefault := proxyDirectiveIndex(directives, "script-src-elem"), false
	if at < 0 {
		at = proxyDirectiveIndex(directives, "script-src")
	}
	if at < 0 {
		at, fromDefault = proxyDirectiveIndex(directives, "default-src"), true
	}
	if at < 0 {
		return directives
	}
	sources := []string{"script-src"}
	unsafeInline, strict := false, false
	for _, source := range directives[at][1:] {
		lower := strings.ToLower(source)
		switch {
		case lower == "'none'":
			continue
		case lower == "'unsafe-inline'":
			unsafeInline = true
		case isStrictProxyScriptSource(lower):
			strict = true
		}
		sources = append(sources, source)
	}
	if unsafeInline && !strict {
		return directives
	}
	sources = append(sources, proxyShimHash)
	if fromDefault {
		return append(directives, sources)
	}
	sources[0] = directives[at][0]
	directives[at] = sources
	return directives
}

func isStrictProxyScriptSource(source string) bool {
	return strings.HasPrefix(source, "'nonce-") || strings.HasPrefix(source, "'sha256-") ||
		strings.HasPrefix(source, "'sha384-") || strings.HasPrefix(source, "'sha512-") || source == "'strict-dynamic'"
}

// rewriteProxiedHTML gives the page a <base href> of its upstream URL, so
// relative styles, images, scripts and links resolve against the site,
// injects ProxyShimJS, and rewrites <meta http-equiv="Content-Security-Policy">
// like the header. An existing <base> is kept; a relative one is resolved
// against the upstream.
// (A <meta> X-Frame-Options needs no handling: browsers ignore it.)
func rewriteProxiedHTML(body []byte, final *url.URL, servedInsecure bool, proxyOrigin, proxyEndpoint string, rules map[string]map[string]string) []byte {
	assetEndpoint := ""
	if rules != nil {
		assetEndpoint = proxyEndpoint
	}
	body = rewriteProxyMetaCSP(body, final, servedInsecure, proxyOrigin, assetEndpoint)
	body, inject, base := prepareProxyHTMLBase(body, final)
	body = rewriteProxyAssetTags(body, final, base, proxyEndpoint, rules)
	at := 0
	for _, re := range []*regexp.Regexp{proxyHeadTagRE, proxyHTMLTagRE, proxyDoctypeRE} {
		if loc := re.FindIndex(body); loc != nil {
			at = loc[1]
			break
		}
	}
	return bytes.Join([][]byte{body[:at], inject, body[at:]}, nil)
}

func rewriteProxyMetaCSP(body []byte, final *url.URL, servedInsecure bool, proxyOrigin, assetEndpoint string) []byte {
	return proxyMetaCSPRE.ReplaceAllFunc(body, func(tag []byte) []byte {
		return proxyMetaAttrRE.ReplaceAllFunc(tag, func(attr []byte) []byte {
			value := attr[bytes.IndexByte(attr, '=')+1:]
			value = bytes.TrimSpace(value)
			policy := html.UnescapeString(string(value[1 : len(value)-1]))
			return []byte(`content="` + html.EscapeString(rewriteCSP(policy, final, servedInsecure, proxyOrigin, assetEndpoint)) + `"`)
		})
	})
}

func rewriteProxyAssetTags(body []byte, final, base *url.URL, endpoint string, rules map[string]map[string]string) []byte {
	matchHost := func(host string) bool { return proxyHeadersForHost(rules, host) != nil }
	for _, asset := range []struct {
		tag, attr, module *regexp.Regexp
		stripCrossorigin  bool
	}{
		{proxyLinkTagRE, proxyHrefAttrRE, proxyRelModPreRE, true},
		{proxyImgTagRE, proxySrcAttrRE, nil, true},
		{proxyScriptTagRE, proxySrcAttrRE, proxyTypeModuleRE, false},
	} {
		body = asset.tag.ReplaceAllFunc(body, func(tag []byte) []byte {
			if endpoint != "" && rules != nil {
				if out := rewriteTagAttrToProxy(tag, asset.attr, base, endpoint, matchHost); out != nil {
					return proxyCrossOriginRE.ReplaceAll(out, nil)
				}
			}
			// Modules have always used the proxy for CORS, including on pages
			// without configured headers. Ordinary links and images use no-cors.
			if endpoint != "" && asset.module != nil && asset.module.Match(tag) {
				if out := rewriteTagAttrToProxy(tag, asset.attr, final, endpoint, nil); out != nil {
					return out
				}
				return tag
			}
			if asset.stripCrossorigin {
				return proxyCrossOriginRE.ReplaceAll(tag, nil)
			}
			return tag
		})
	}
	return body
}

func prepareProxyHTMLBase(body []byte, final *url.URL) ([]byte, []byte, *url.URL) {
	inject := []byte("<script>" + string(ProxyShimJS) + "</script>")
	loc := proxyBaseTagRE.FindSubmatchIndex(body)
	if loc == nil {
		inject = append([]byte(`<base href="`+html.EscapeString(final.String())+`">`), inject...)
		return body, inject, final
	}
	ref, err := parseProxyHTMLRef(body[loc[2]:loc[3]])
	if err != nil {
		return body, inject, final
	}
	base := final.ResolveReference(ref)
	if !ref.IsAbs() {
		abs := `"` + html.EscapeString(base.String()) + `"`
		body = bytes.Join([][]byte{body[:loc[2]], []byte(abs), body[loc[3]:]}, nil)
	}
	return body, inject, base
}

func parseProxyHTMLRef(value []byte) (*url.URL, error) {
	raw := strings.Trim(string(value), `"'`)
	return url.Parse(strings.TrimSpace(html.UnescapeString(raw)))
}

func rewriteTagAttrToProxy(tag []byte, attrRE *regexp.Regexp, base *url.URL, proxyEndpoint string, matchHost func(string) bool) []byte {
	loc := attrRE.FindSubmatchIndex(tag)
	if loc == nil {
		return nil
	}
	ref, err := parseProxyHTMLRef(tag[loc[2]:loc[3]])
	if err != nil {
		return nil
	}
	resolved := base.ResolveReference(ref)
	if err := checkProxyURL(resolved); err != nil {
		return nil
	}
	if matchHost != nil && !matchHost(resolved.Hostname()) {
		return nil
	}
	proxied := proxyEndpoint + "?url=" + url.QueryEscape(resolved.String())
	out := bytes.Join([][]byte{tag[:loc[2]], []byte(`"` + html.EscapeString(proxied) + `"`), tag[loc[3]:]}, nil)
	return proxyIntegrityRE.ReplaceAll(out, nil)
}
