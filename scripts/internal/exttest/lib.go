package exttest

import (
	"encoding/json"
	"fmt"
)

// js writes v as a JavaScript literal.
func js(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(raw)
}

// testLib checks the functions of extension/lib.js by themselves, where the content script runs.
func (s *suite) testLib() error {
	p, err := s.open("https://" + siteHost + "/example")
	if err != nil {
		return err
	}
	defer p.close()

	type fileOf struct {
		Repo string `json:"repo"`
		Name string `json:"name"`
		Kind string `json:"kind"`
		Raw  string `json:"rawPath"`
	}
	const repo = "/example/diagrams/"
	const diagrams = "example/diagrams"
	files := []struct {
		path string
		want *fileOf
	}{
		{repo + "blob/main/docs/map.pjpd.json", &fileOf{diagrams, "map.pjpd.json", "diagram", repo + "raw/main/docs/map.pjpd.json"}},
		{repo + "blob/main/docs/map.pjpdjson", &fileOf{diagrams, "map.pjpdjson", "diagram", repo + "raw/main/docs/map.pjpdjson"}},
		{repo + "blob/main/MAP.PJPD.JSON", &fileOf{diagrams, "MAP.PJPD.JSON", "diagram", repo + "raw/main/MAP.PJPD.JSON"}},
		{repo + "blob/main/Map.PjpdJson", &fileOf{diagrams, "Map.PjpdJson", "diagram", repo + "raw/main/Map.PjpdJson"}},
		{repo + "blob/main/.pjpd.json", &fileOf{diagrams, ".pjpd.json", "diagram", repo + "raw/main/.pjpd.json"}},
		{repo + "blob/main/.pjpdjson", &fileOf{diagrams, ".pjpdjson", "diagram", repo + "raw/main/.pjpdjson"}},
		{repo + "blob/feature/new-map/docs/map.pjpd.json", &fileOf{diagrams, "map.pjpd.json", "diagram", repo + "raw/feature/new-map/docs/map.pjpd.json"}},
		{repo + "blob/v1.2.0/map.ja.pjpd.json", &fileOf{diagrams, "map.ja.pjpd.json", "diagram", repo + "raw/v1.2.0/map.ja.pjpd.json"}},
		{repo + "blob/main/my%20docs/my%20map%231%25.pjpd.json", &fileOf{diagrams, "my map#1%.pjpd.json", "diagram", repo + "raw/main/my%20docs/my%20map%231%25.pjpd.json"}},
		{repo + "blob/main/%E5%9B%B3.pjpd.json", &fileOf{diagrams, "図.pjpd.json", "diagram", repo + "raw/main/%E5%9B%B3.pjpd.json"}},
		{repo + "blob/main/package.json", &fileOf{diagrams, "package.json", "json", repo + "raw/main/package.json"}},
		{repo + "blob/main/DATA.JSON", &fileOf{diagrams, "DATA.JSON", "json", repo + "raw/main/DATA.JSON"}},
		{repo + "blob/main/mappjpd.json", &fileOf{diagrams, "mappjpd.json", "json", repo + "raw/main/mappjpd.json"}},
		{"/", nil},
		{"/example/diagrams", nil},
		{repo + "tree/main/map.pjpd.json", nil},
		{repo + "blame/main/map.pjpd.json", nil},
		{repo + "edit/main/map.pjpd.json", nil},
		{repo + "raw/main/map.pjpd.json", nil},
		{repo + "commits/main/map.pjpd.json", nil},
		{"/orgs/example/diagrams/blob/main/map.pjpd.json", nil},
		{repo + "blob/main", nil},
		{repo + "blob/map.pjpd.json", nil},
		{repo + "blob/main/map.pjpd.json/", nil},
		{repo + "blob/main/map.pjpd.json.md", nil},
		{repo + "blob/main/map.jsonc", nil},
		{repo + "blob/main/mapjson", nil},
		{repo + "blob/main/README.md", nil},
		{repo + "blob/main/%E0%A4%A.pjpd.json", nil},
	}
	for _, f := range files {
		var got *fileOf
		if err := p.script("fileOf("+js(f.path)+")", &got); err != nil {
			return err
		}
		s.eq("fileOf "+f.path, got, f.want)
	}

	pjpd := `"editor":{"name":"pJPD","url":"https://github.com/pollenjp/pjpd","license":"MIT"}`
	contents := []struct {
		what, text string
		want       any
	}{
		{"pJPD's editor", `{` + pjpd + `,"nodes":[]}`, "diagram"},
		{"pJPD's editor after a byte order mark", "\ufeff{" + pjpd + `,"nodes":[]}`, "diagram"},
		{"pJPD's editor further down", `{"id":"a","nodes":[{"id":"a"}],` + pjpd + `}`, "diagram"},
		{"pJPD's editor first in a file that is broken further on", "{\n  \"editor\": {\n    \"name\": \"pJPD\"\n  },\n  \"nodes\": [{\"id\": ", "diagram"},
		{"a broken file that names pJPD somewhere else", `{"note":"\"editor\": {\"name\": \"pJPD\"}","nodes":[`, nil},
		{"pJPD's editor not at the top level", `{"meta":{` + pjpd + `}}`, nil},
		{"pJPD's editor in a list", `[{` + pjpd + `}]`, nil},
		{"an editor that is a text", `{"editor":"pJPD"}`, nil},
		{"an editor in other letters", `{"editor":{"name":"pjpd"}}`, nil},
		{"nodes and edges as lists", `{"nodes":[{"id":"a"},{"id":"b"}],"edges":[["a","b","reads"]]}`, "maybe"},
		{"nodes and edges as objects, with numbers as ids", `{"nodes":[{"id":0},{"id":2}],"edges":[{"from":0,"to":2}]}`, "maybe"},
		{"nodes and edges of a diagram that carries an older name of the editor", `{"editor":{"name":"arch-diagram-editor"},"nodes":[{"id":"a"},{"id":"b"}],"edges":[["a","b"]]}`, "maybe"},
		{"links in place of edges", `{"nodes":[{"id":"a"},{"id":"b"}],"links":[{"source":"a","target":"b"}]}`, nil},
		{"edges with source and target", `{"nodes":[{"id":"a"},{"id":"b"}],"edges":[{"id":"e","source":"a","target":"b"}]}`, nil},
		{"an edge to a node that is not there", `{"nodes":[{"id":"a"}],"edges":[["a","b"]]}`, nil},
		{"nodes without ids", `{"nodes":[{"name":"a"},{"name":"b"}],"edges":[{"from":"a","to":"b"}]}`, nil},
		{"nodes without edges", `{"nodes":[{"id":"a"}],"edges":[]}`, nil},
		{"edges without nodes", `{"nodes":[],"edges":[["a","b"]]}`, nil},
		{"nodes in an object", `{"nodes":{"a":{"id":"a"}},"edges":[["a","a"]]}`, nil},
		{"a package", `{"name":"a","version":"1.0.0","dependencies":{}}`, nil},
		{"nothing", ``, nil},
		{"null", `null`, nil},
		{"a number", `42`, nil},
		{"no JSON", `# notes`, nil},
	}
	for _, c := range contents {
		var got any
		if err := p.script("judge("+js(c.text)+")", &got); err != nil {
			return err
		}
		s.eq("judge: "+c.what, got, c.want)
	}

	defaults := `{"show":"window","corner":"top-right","width":480,"height":320,"lang":"auto","theme":"github"}`
	settings := []struct{ what, stored, want string }{
		{"nothing stored", `undefined`, defaults},
		{"no object", `"window"`, defaults},
		{"all stored", `{"show":"button","corner":"bottom-left","width":600,"height":400,"lang":"ja","theme":"dark"}`,
			`{"show":"button","corner":"bottom-left","width":600,"height":400,"lang":"ja","theme":"dark"}`},
		{"values that do not exist", `{"show":"always","corner":1,"width":"wide","height":null,"lang":"fr","theme":"","more":1}`, defaults},
		{"sizes below the least", `{"width":10,"height":-5}`,
			`{"show":"window","corner":"top-right","width":240,"height":160,"lang":"auto","theme":"github"}`},
		{"sizes above the most, and one with a fraction", `{"width":99999,"height":500.6}`,
			`{"show":"window","corner":"top-right","width":1200,"height":501,"lang":"auto","theme":"github"}`},
	}
	for _, c := range settings {
		var got any
		if err := p.script("cleanSettings("+c.stored+")", &got); err != nil {
			return err
		}
		s.eq("cleanSettings: "+c.what, got, json.RawMessage(c.want))
	}

	const commit = "0123456789abcdef0123456789abcdef01234567"
	carried := func(ref, path, oid string) string {
		return `<script type="application/json" data-target="react-app.embeddedData">` +
			js(map[string]any{"payload": map[string]any{"codeViewBlobRoute": map[string]any{}, "codeViewLayoutRoute": map[string]any{
				"path": path, "refInfo": map[string]any{"name": ref, "currentOid": oid}}}}) + `</script>`
	}
	commits := []struct {
		what, html, path string
		want             any
	}{
		{"the page tells its commit", carried("main", "docs/map.pjpd.json", commit), repo + "blob/main/docs/map.pjpd.json", repo + "raw/" + commit + "/docs/map.pjpd.json"},
		{"a branch with a slash, and a name that is encoded in the address", carried("feature/new", "my docs/図.pjpd.json", commit),
			repo + "blob/feature/new/my%20docs/%E5%9B%B3.pjpd.json", repo + "raw/" + commit + "/my%20docs/%E5%9B%B3.pjpd.json"},
		{"the data at the top of the payload, as GitHub had it before", `<script type="application/json" data-target="react-app.embeddedData">` +
			js(map[string]any{"payload": map[string]any{"path": "map.pjpd.json", "refInfo": map[string]any{"name": "main", "currentOid": commit}}}) + `</script>`,
			repo + "blob/main/map.pjpd.json", repo + "raw/" + commit + "/map.pjpd.json"},
		{"the data of another file", carried("main", "docs/other.pjpd.json", commit), repo + "blob/main/docs/map.pjpd.json", nil},
		{"the data of another branch", carried("next", "docs/map.pjpd.json", commit), repo + "blob/main/docs/map.pjpd.json", nil},
		{"something else in place of a commit", carried("main", "map.pjpd.json", "../../evil"), repo + "blob/main/map.pjpd.json", nil},
		{"data that is no JSON", `<script type="application/json" data-target="react-app.embeddedData">{</script>`, repo + "blob/main/map.pjpd.json", nil},
		{"no data", `<p>a page</p>`, repo + "blob/main/map.pjpd.json", nil},
	}
	for _, c := range commits {
		var got any
		expr := fmt.Sprintf(`rawPathOfCommit(new DOMParser().parseFromString(%s, 'text/html'), %s)`, js(c.html), js(c.path))
		if err := p.script(expr, &got); err != nil {
			return err
		}
		s.eq("rawPathOfCommit: "+c.what, got, c.want)
	}

	var themes, texts any
	if err := p.script(`['auto', 'light', 'dark', undefined].map(mode => {
		const doc = new DOMParser().parseFromString('<p></p>', 'text/html');
		if (mode) doc.documentElement.dataset.colorMode = mode;
		return [themeOf({ theme: 'github' }, doc), themeOf({ theme: 'light' }, doc)];
	})`, &themes); err != nil {
		return err
	}
	s.eq("themeOf: GitHub's own theme, or the one that was set", themes, [][]string{{"system", "light"}, {"light", "light"}, {"dark", "light"}, {"system", "light"}})
	for _, c := range []struct {
		browser string
		want    []string
	}{{"en-US", []string{"en", "en", "ja"}}, {"ja", []string{"ja", "en", "ja"}}, {"fr", []string{"en", "en", "ja"}}} {
		var langs any
		if err := p.speak(c.browser); err != nil {
			return err
		}
		if err := p.script(`['auto', 'en', 'ja'].map(lang => langOf({ lang }))`, &langs); err != nil {
			return err
		}
		s.eq("langOf: the language of a browser in "+c.browser+", or the one that was set", langs, c.want)
	}
	if err := p.script(`Object.keys(TEXTS.en).filter(k => typeof TEXTS.en[k] !== typeof TEXTS.ja[k]).concat(Object.keys(TEXTS.ja).filter(k => !(k in TEXTS.en)))`, &texts); err != nil {
		return err
	}
	s.eq("Every text is there in English and in Japanese", texts, []string{})
	return nil
}
