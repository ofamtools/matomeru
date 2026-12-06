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
// upstream and passes no cookies back.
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
	proxyBaseTagRE      = regexp.MustCompile(`(?is)<base\b[^>]*\bhref\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)[^>]*>`)
	proxyHeadTagRE      = regexp.MustCompile(`(?is)<head\b[^>]*>`)
	proxyHTMLTagRE      = regexp.MustCompile(`(?is)<html\b[^>]*>`)
	proxyDoctypeRE      = regexp.MustCompile(`(?is)<!doctype\b[^>]*>`)
	proxyMetaCSPRE      = regexp.MustCompile(`(?is)<meta\b[^>]*\bhttp-equiv\s*=\s*["']?content-security-policy["']?[^>]*>`)
	proxyMetaAttrRE     = regexp.MustCompile(`(?is)\bcontent\s*=\s*("[^"]*"|'[^']*')`)
	proxyLinkOrImgTagRE = regexp.MustCompile(`(?is)<(?:link|img)\b[^>]*>`)
	proxyScriptTagRE    = regexp.MustCompile(`(?is)<script\b[^>]*>`)
	proxyCrossOriginRE  = regexp.MustCompile(`(?is)\s+\bcrossorigin(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+))?`)
	proxyIntegrityRE    = regexp.MustCompile(`(?is)\s+\bintegrity\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)`)
	proxyTypeModuleRE   = regexp.MustCompile(`(?is)\btype\s*=\s*(?:"module"|'module'|module(?:\s|>))`)
	proxyRelModPreRE    = regexp.MustCompile(`(?is)\brel\s*=\s*(?:"[^"]*\bmodulepreload\b[^"]*"|'[^']*\bmodulepreload\b[^']*'|modulepreload(?:\s|>))`)
	proxySrcAttrRE      = regexp.MustCompile(`(?is)(\bsrc\s*=\s*)("[^"]*"|'[^']*'|[^\s>]+)`)
	proxyHrefAttrRE     = regexp.MustCompile(`(?is)(\bhref\s*=\s*)("[^"]*"|'[^']*'|[^\s>]+)`)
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
	proxyOrigin, proxyEndpoint := proxySelfURLs(r, h.basePath)
	for _, policy := range resp.Header.Values("Content-Security-Policy") {
		for _, one := range strings.Split(policy, ",") {
			if rewritten := rewriteCSP(one, final, r.TLS == nil, proxyOrigin); rewritten != "" {
				out.Add("Content-Security-Policy", rewritten)
			}
		}
	}
	out.Add("Content-Security-Policy", proxySandboxCSP)
	out.Set("X-Md-Proxy-Final-Url", final.String())

	// Only an HTML body the proxy can read is rewritten. Go's transport has
	// already undone gzip; any other encoding passes through untouched.
	// Non-HTML assets (ES modules, CSS, fonts) get ACAO: * so opaque-origin
	// proxied frames can load them; /md/view and /md/api/* never send ACAO.
	if !isHTMLContentType(resp.Header.Get("Content-Type")) || resp.Header.Get("Content-Encoding") != "" {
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
	_, _ = w.Write(rewriteProxiedHTML(body, final, r.TLS == nil, proxyOrigin, proxyEndpoint))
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
func rewriteCSP(policy string, upstream *url.URL, servedInsecure bool, proxyOrigin string) string {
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

// allowProxyShim adds proxyShimHash to the directive that governs inline
// scripts: script-src-elem, else script-src, else a new script-src copied
// from default-src. A directive that already allows every inline script
// ('unsafe-inline' with no nonce or hash) is left alone, because a hash beside
// it would switch 'unsafe-inline' off for the page's own scripts.
func allowProxyShim(directives [][]string) [][]string {
	find := func(name string) int {
		for i, fields := range directives {
			if fields[0] == name {
				return i
			}
		}
		return -1
	}
	at, fromDefault := find("script-src-elem"), false
	if at < 0 {
		at = find("script-src")
	}
	if at < 0 {
		at, fromDefault = find("default-src"), true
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
		case strings.HasPrefix(lower, "'nonce-"), strings.HasPrefix(lower, "'sha256-"), strings.HasPrefix(lower, "'sha384-"), strings.HasPrefix(lower, "'sha512-"), lower == "'strict-dynamic'":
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

// rewriteProxiedHTML gives the page a <base href> of its upstream URL, so
// relative styles, images, scripts and links resolve against the site,
// injects ProxyShimJS, and rewrites <meta http-equiv="Content-Security-Policy">
// like the header. An existing <base> is kept; a relative one is resolved
// against the upstream.
// (A <meta> X-Frame-Options needs no handling: browsers ignore it.)
func rewriteProxiedHTML(body []byte, final *url.URL, servedInsecure bool, proxyOrigin, proxyEndpoint string) []byte {
	body = proxyMetaCSPRE.ReplaceAllFunc(body, func(tag []byte) []byte {
		return proxyMetaAttrRE.ReplaceAllFunc(tag, func(attr []byte) []byte {
			value := attr[bytes.IndexByte(attr, '=')+1:]
			value = bytes.TrimSpace(value)
			policy := html.UnescapeString(string(value[1 : len(value)-1]))
			return []byte(`content="` + html.EscapeString(rewriteCSP(policy, final, servedInsecure, proxyOrigin)) + `"`)
		})
	})

	// Strip crossorigin from <link> and <img> so stylesheets (e.g. Nuxt/Vite
	// <link rel="stylesheet" crossorigin>) load in no-cors mode instead of being
	// dropped when the upstream omits Access-Control-Allow-Origin. Module
	// preloads route through /proxy (which adds ACAO: *) so ES modules load.
	body = proxyLinkOrImgTagRE.ReplaceAllFunc(body, func(tag []byte) []byte {
		if proxyEndpoint != "" && proxyRelModPreRE.Match(tag) {
			return rewriteTagAttrToProxy(tag, proxyHrefAttrRE, final, proxyEndpoint)
		}
		return proxyCrossOriginRE.ReplaceAll(tag, nil)
	})
	if proxyEndpoint != "" {
		body = proxyScriptTagRE.ReplaceAllFunc(body, func(tag []byte) []byte {
			if !proxyTypeModuleRE.Match(tag) {
				return tag
			}
			return rewriteTagAttrToProxy(tag, proxySrcAttrRE, final, proxyEndpoint)
		})
	}

	inject := []byte("<script>" + string(ProxyShimJS) + "</script>")
	if loc := proxyBaseTagRE.FindSubmatchIndex(body); loc != nil {
		raw := strings.Trim(string(body[loc[2]:loc[3]]), `"'`)
		ref, err := url.Parse(strings.TrimSpace(html.UnescapeString(raw)))
		if err == nil && !ref.IsAbs() {
			abs := `"` + html.EscapeString(final.ResolveReference(ref).String()) + `"`
			body = bytes.Join([][]byte{body[:loc[2]], []byte(abs), body[loc[3]:]}, nil)
		}
	} else {
		inject = append([]byte(`<base href="`+html.EscapeString(final.String())+`">`), inject...)
	}
	at := 0
	for _, re := range []*regexp.Regexp{proxyHeadTagRE, proxyHTMLTagRE, proxyDoctypeRE} {
		if loc := re.FindIndex(body); loc != nil {
			at = loc[1]
			break
		}
	}
	return bytes.Join([][]byte{body[:at], inject, body[at:]}, nil)
}

func rewriteTagAttrToProxy(tag []byte, attrRE *regexp.Regexp, final *url.URL, proxyEndpoint string) []byte {
	loc := attrRE.FindSubmatchIndex(tag)
	if loc == nil {
		return tag
	}
	raw := strings.Trim(string(tag[loc[4]:loc[5]]), `"'`)
	ref, err := url.Parse(strings.TrimSpace(html.UnescapeString(raw)))
	if err != nil {
		return tag
	}
	resolved := final.ResolveReference(ref)
	if resolved.Scheme != "http" && resolved.Scheme != "https" {
		return tag
	}
	proxied := proxyEndpoint + "?url=" + url.QueryEscape(resolved.String())
	out := bytes.Join([][]byte{tag[:loc[4]], []byte(`"` + html.EscapeString(proxied) + `"`), tag[loc[5]:]}, nil)
	return proxyIntegrityRE.ReplaceAll(out, nil)
}
