package web

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func TestEmbeddedI18nCompleteness(t *testing.T) {
	fsys := StaticFS()
	readAsset := func(name string) string {
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return string(b)
	}

	indexHTML := readAsset("index.html")
	i18nJS := readAsset("i18n.js")
	chartsJS := readAsset("charts.js")
	appJS := readAsset("app.js")

	const startMarker = "/*__I18N_JSON_START__*/"
	const endMarker = "/*__I18N_JSON_END__*/"
	startIdx := strings.Index(i18nJS, startMarker)
	endIdx := strings.Index(i18nJS, endMarker)
	if startIdx < 0 || endIdx <= startIdx {
		t.Fatalf("could not locate i18n JSON markers in web/static/i18n.js")
	}
	rawJSON := strings.TrimSpace(i18nJS[startIdx+len(startMarker) : endIdx])

	var bundles map[string]map[string]string
	if err := json.Unmarshal([]byte(rawJSON), &bundles); err != nil {
		t.Fatalf("unmarshal i18n translations JSON: %v", err)
	}

	expectedLocales := []string{"en", "ja", "de", "fr", "zh-TW", "zh-CN", "ko"}
	if len(bundles) != len(expectedLocales) {
		t.Fatalf("locale count = %d, want %d", len(bundles), len(expectedLocales))
	}
	for _, loc := range expectedLocales {
		if _, ok := bundles[loc]; !ok {
			t.Fatalf("missing locale %q in i18n.js", loc)
		}
	}

	placeholderRe := regexp.MustCompile(`\{([a-zA-Z0-9_]+)\}`)
	extractPlaceholders := func(s string) string {
		matches := placeholderRe.FindAllStringSubmatch(s, -1)
		parts := make([]string, 0, len(matches))
		for _, m := range matches {
			parts = append(parts, m[1])
		}
		sort.Strings(parts)
		return strings.Join(parts, ",")
	}

	enDict := bundles["en"]
	if len(enDict) == 0 {
		t.Fatalf("en locale dictionary must not be empty")
	}

	for _, loc := range expectedLocales {
		dict := bundles[loc]
		for k, enVal := range enDict {
			val, ok := dict[k]
			if !ok {
				t.Errorf("locale %q missing key %q", loc, k)
				continue
			}
			if strings.TrimSpace(val) == "" {
				t.Errorf("locale %q has empty value for key %q", loc, k)
			}
			if extractPlaceholders(val) != extractPlaceholders(enVal) {
				t.Errorf("locale %q key %q placeholder mismatch: got %q (%q), want %q (%q)",
					loc, k, extractPlaceholders(val), val, extractPlaceholders(enVal), enVal)
			}
		}
		for k := range dict {
			if _, ok := enDict[k]; !ok {
				t.Errorf("locale %q has extra key %q missing from en", loc, k)
			}
		}
	}

	// Verify script load order and language selector options in index.html
	posI18n := strings.Index(indexHTML, `src="/i18n.js"`)
	posCharts := strings.Index(indexHTML, `src="/charts.js"`)
	posApp := strings.Index(indexHTML, `src="/app.js"`)
	if posI18n < 0 || posCharts < 0 || posApp < 0 || !(posI18n < posCharts && posCharts < posApp) {
		t.Fatalf("expected /i18n.js before /charts.js before /app.js in index.html")
	}
	for _, loc := range expectedLocales {
		opt := fmt.Sprintf(`<option value="%s" lang="%s">`, loc, loc)
		if count := strings.Count(indexHTML, opt); count != 2 {
			t.Errorf("index.html option %q count = %d, want 2 (auth & sidebar selectors)", opt, count)
		}
	}

	// Verify every DOM data-i18n* reference exists in en
	domKeyRe := regexp.MustCompile(`data-i18n(?:-[a-z-]+)?="([^"]+)"`)
	for _, m := range domKeyRe.FindAllStringSubmatch(indexHTML, -1) {
		if _, ok := enDict[m[1]]; !ok {
			t.Errorf("index.html references missing i18n key %q", m[1])
		}
	}

	// Verify every literal t("...") / tr("...") key in app.js & charts.js exists in en
	jsKeyRe := regexp.MustCompile(`\b(?:t|tr)\("([a-zA-Z0-9_.-]+)"`)
	for _, pair := range []struct {
		name string
		src  string
	}{
		{"charts.js", chartsJS},
		{"app.js", appJS},
	} {
		for _, m := range jsKeyRe.FindAllStringSubmatch(pair.src, -1) {
			if _, ok := enDict[m[1]]; !ok {
				t.Errorf("%s references missing i18n key %q", pair.name, m[1])
			}
		}
	}

	// Verify view title/sub keys referenced dynamically via view.<name>.title/sub
	for _, v := range []string{"dashboard", "ledger", "members", "audits", "submarines", "settings"} {
		for _, suffix := range []string{"title", "sub"} {
			key := fmt.Sprintf("view.%s.%s", v, suffix)
			if _, ok := enDict[key]; !ok {
				t.Errorf("missing dynamic view key %q", key)
			}
		}
	}
}

func TestEmbeddedStaticCSPAndNoUnsafeDOM(t *testing.T) {
	fsys := StaticFS()
	readAsset := func(name string) string {
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return string(b)
	}

	indexHTML := readAsset("index.html")
	scriptOpenRe := regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)
	for _, m := range scriptOpenRe.FindAllStringSubmatch(indexHTML, -1) {
		attrs := m[1]
		body := strings.TrimSpace(m[2])
		if !regexp.MustCompile(`(?i)\bsrc\s*=`).MatchString(attrs) {
			t.Errorf("inline <script> without src attribute found in index.html: %q", m[0])
		}
		if body != "" {
			t.Errorf("inline <script> body forbidden by CSP found in index.html: %q", body)
		}
	}
	if m := regexp.MustCompile(`(?i)\son[a-z]+\s*=`).FindString(indexHTML); m != "" {
		t.Errorf("inline event handler attribute %q forbidden by CSP found in index.html", m)
	}
	if m := regexp.MustCompile(`(?i)\sstyle\s*=`).FindString(indexHTML); m != "" {
		t.Errorf("inline style attribute %q forbidden by CSP found in index.html", m)
	}

	unsafeJSRe := regexp.MustCompile(`\b(?:innerHTML|outerHTML|insertAdjacentHTML)\b|\bdocument\.write\b|\beval\s*\(|\bnew\s+Function\b`)
	for _, jsFile := range []string{"app.js", "charts.js", "i18n.js"} {
		src := readAsset(jsFile)
		if m := unsafeJSRe.FindString(src); m != "" {
			t.Errorf("%s contains unsafe DOM/eval construct %q", jsFile, m)
		}
	}
}
