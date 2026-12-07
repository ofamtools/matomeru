package mdweb

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAssetOverrideDirectoryPrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("MTM_MDWEB_DIR", "")
	wantDefault := filepath.Join(home, ".config", "matomeru", "mdweb")
	if got := resolveAssetsDir(""); got != wantDefault {
		t.Fatalf("default override directory = %q, want %q", got, wantDefault)
	}

	envDir, explicitDir := t.TempDir(), t.TempDir()
	t.Setenv("MTM_MDWEB_DIR", envDir)
	if got := resolveAssetsDir(""); got != envDir {
		t.Fatalf("environment override directory = %q, want %q", got, envDir)
	}
	if got := resolveAssetsDir(explicitDir); got != explicitDir {
		t.Fatalf("explicit override directory = %q, want %q", got, explicitDir)
	}
}

func TestAssetOverridesReadFreshBytes(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler(Config{AssetsDir: dir, BasePath: "/md"})
	t.Cleanup(h.Close)
	get := func(route, etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, route, nil)
		req.Header.Set("If-None-Match", etag)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	for _, tt := range []struct {
		name string
		data []byte
	}{
		{"app.css", AppCSS},
		{"app.js", AppJS},
		{"side_by_side.js", SideBySideJS},
		{"index.js", IndexJS},
	} {
		t.Run(tt.name, func(t *testing.T) {
			route := "/md/static/" + tt.name
			original := get(route, "")
			embeddedETag := original.Header().Get("ETag")
			embeddedCache := original.Header().Get("Cache-Control")
			if original.Code != http.StatusOK || original.Body.String() != string(tt.data) ||
				embeddedETag == "" || embeddedCache != "public, max-age=300, must-revalidate" {
				t.Fatalf("embedded asset status = %d, headers = %v", original.Code, original.Header())
			}

			override := filepath.Join(dir, tt.name)
			mustWriteFile(t, override, "/* v1 */")
			first := get(route, embeddedETag)
			firstETag := first.Header().Get("ETag")
			if first.Code != http.StatusOK || first.Body.String() != "/* v1 */" ||
				firstETag == "" || firstETag == embeddedETag || first.Header().Get("Cache-Control") != "no-cache" {
				t.Fatalf("first disk asset status = %d, headers = %v, body = %q", first.Code, first.Header(), first.Body)
			}

			mustWriteFile(t, override, "/* v2 */")
			updated := get(route, firstETag)
			updatedETag := updated.Header().Get("ETag")
			if updated.Code != http.StatusOK || updated.Body.String() != "/* v2 */" || updatedETag == "" || updatedETag == firstETag {
				t.Fatalf("updated disk asset status = %d, headers = %v, body = %q", updated.Code, updated.Header(), updated.Body)
			}
			if unchanged := get(route, updatedETag); unchanged.Code != http.StatusNotModified || unchanged.Body.Len() != 0 {
				t.Fatalf("conditional disk request status = %d, body length = %d", unchanged.Code, unchanged.Body.Len())
			}

			if err := os.Remove(override); err != nil {
				t.Fatal(err)
			}
			fallback := get(route, updatedETag)
			if fallback.Code != http.StatusOK || fallback.Body.String() != string(tt.data) ||
				fallback.Header().Get("ETag") != embeddedETag || fallback.Header().Get("Cache-Control") != embeddedCache {
				t.Fatalf("embedded fallback status = %d, headers = %v", fallback.Code, fallback.Header())
			}
			overrideURL := route + "?overrides=" + tt.name
			if stale := get(overrideURL, updatedETag); stale.Code != http.StatusOK || stale.Header().Get("Cache-Control") != "no-cache" {
				t.Fatalf("fallback at the override URL status = %d, headers = %v", stale.Code, stale.Header())
			}
		})
	}
}

func TestAssetOverrideLinksRefreshWithPage(t *testing.T) {
	root, assets := t.TempDir(), t.TempDir()
	filename := "a & b.md"
	doc := filepath.Join(root, filename)
	mustWriteFile(t, doc, "# Example\n")
	h := NewHandler(Config{RootDir: root, AssetsDir: assets, BasePath: "/md"})
	t.Cleanup(h.Close)

	get := func(route string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, route, nil))
		return rec
	}
	viewURL := "/md/view?file=" + url.QueryEscape(filename)
	for _, route := range []string{viewURL, "/md/index"} {
		page := get(route)
		body := page.Body.String()
		if page.Code != http.StatusOK || !strings.Contains(body, `href="/md/static/app.css"`) || strings.Contains(body, "/static/custom.css") {
			t.Fatalf("page %q should link just the embedded stylesheet, status = %d", route, page.Code)
		}
		if route == viewURL && !strings.Contains(body, `data-copy-path="`+escapeHTML(doc)+`"`) {
			t.Fatalf("view %q is missing the resolved absolute copy path %q", route, doc)
		}
	}

	mustWriteFile(t, filepath.Join(assets, "app.css"), "/* app */")
	custom := filepath.Join(assets, "custom.css")
	mustWriteFile(t, custom, "/* custom */")
	const overrideQuery = "?overrides=app.css,custom.css"
	for _, route := range []string{viewURL, "/md/index"} {
		page := get(route)
		body := page.Body.String()
		appIndex := strings.Index(body, `href="/md/static/app.css`+overrideQuery+`"`)
		customIndex := strings.Index(body, `href="/md/static/custom.css`+overrideQuery+`"`)
		if page.Code != http.StatusOK || appIndex == -1 || customIndex <= appIndex {
			t.Fatalf("page %q should link both disk stylesheets in order, status = %d", route, page.Code)
		}
	}
	customURL := "/md/static/custom.css" + overrideQuery
	if res := get(customURL); res.Code != http.StatusOK || res.Body.String() != "/* custom */" || res.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("custom stylesheet status = %d, headers = %v, body = %q", res.Code, res.Header(), res.Body)
	}
	if err := os.Remove(custom); err != nil {
		t.Fatal(err)
	}
	if res := get(customURL); res.Code != http.StatusNotFound || res.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("removed custom stylesheet status = %d, headers = %v", res.Code, res.Header())
	}
	if page := get(viewURL); strings.Contains(page.Body.String(), "/static/custom.css") {
		t.Fatal("document still links the removed custom stylesheet")
	}
}
