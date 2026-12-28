package catalog_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"k8s.io/client-go/util/jsonpath"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/catalog"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
)

const descriptionPath = "checks/log_001/check.md"

// The fixtures use Markdown and YAML indentation.
// editorconfig-checker-disable
const description = "---\n" + `title: Installed collectors
node: logging.logging.collectors
scope: cluster
presence: false
values:
  - value: unknown
    status: limitation
    when: Read denied.
    meaning: Could not list the collectors.
sources: []
---

## What it checks

See the **[collector](https://example.com)** and
its ` + "`LoggingService`" + `.

- Inspect the list.
  1. Check namespace.

## How to check it

### 1. List the collectors

` + "```bash\n" + `kubectl --context <context> \
  get loggingservices.logging.netcracker.com -A
` + "```" + `

One line per collector.

## Limits

Configuration only.
`

const nodes = `nodes:
  - {id: logging, parent: null, name: Logging}
  - {id: monitoring, parent: null, name: Monitoring}
  - {id: logging.logging, parent: logging, name: Logging}
  - {id: logging.logging.inputs, parent: logging.logging, name: Inputs}
  - {id: logging.logging.zones, parent: logging.logging, name: Zones}
  - {id: logging.logging.collectors, parent: logging.logging, name: Collectors}
`

// editorconfig-checker-enable

var identity = catalog.Identity{ID: "example-pack", Date: "2026-12-07"}

func TestBuild(t *testing.T) {
	files := rulePack(description, nodes)
	pack, err := catalog.Build(files, identity)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, node := range pack.Nodes {
		ids = append(ids, node.ID)
	}
	wantIDs := []string{"logging", "logging.logging", "logging.logging.collectors"}
	if !reflect.DeepEqual(ids, wantIDs) {
		t.Errorf("catalog node IDs = %v, want %v", ids, wantIDs)
	}
	if pack.Catalog != identity {
		t.Errorf("catalog identity = %+v, want %+v", pack.Catalog, identity)
	}
	if len(pack.Checks) != 1 {
		t.Fatalf("catalog checks = %v, want one check", pack.Checks)
	}
	check := pack.Checks[0]
	if check.ID != "LOG-001" {
		t.Errorf("check ID = %q, want LOG-001", check.ID)
	}
	wantRule := catalog.Rule{File: "checks/log_001/rule.rego", Source: "package checks.log_001\n"}
	if check.Rule != wantRule {
		t.Errorf("rule = %+v, want %+v", check.Rule, wantRule)
	}
	if len(check.Steps) != 1 {
		t.Fatalf("steps = %v, want one step", check.Steps)
	}
	wantCommand := "kubectl --context <context> \\\n  get loggingservices.logging.netcracker.com -A"
	if step := check.Steps[0]; step.Title != "List the collectors" || step.Command != wantCommand {
		t.Errorf("step title and command = %q, %q, want %q, %q", step.Title, step.Command, "List the collectors", wantCommand)
	}
	data, err := json.Marshal(check.Summary)
	if err != nil {
		t.Fatal(err)
	}
	wantText := `[
{"type":"paragraph","content":[
{"type":"text","text":"See the "},
{"type":"bold","content":[{"type":"link","href":"https://example.com","content":[{"type":"text","text":"collector"}]}]},
{"type":"text","text":" and its "},
{"type":"code","text":"LoggingService"},
{"type":"text","text":"."}]},
{"type":"list","ordered":false,"items":[[
{"type":"paragraph","content":[{"type":"text","text":"Inspect the list."}]},
{"type":"list","ordered":true,"items":[[{"type":"paragraph","content":[{"type":"text","text":"Check namespace."}]}]]}
]]}]`
	if got, want := string(data), strings.ReplaceAll(wantText, "\n", ""); got != want {
		t.Errorf("summary = %s, want %s", got, want)
	}
}

func TestBuildKeepsSiblingOrder(t *testing.T) {
	files := rulePack(description, nodes)
	files["checks/log_002/check.md"] = &fstest.MapFile{
		Data: []byte(strings.Replace(description, "node: logging.logging.collectors", "node: logging.logging.zones", 1)),
	}
	files["checks/log_002/rule.rego"] = &fstest.MapFile{Data: []byte("package checks.log_002\n")}

	pack, err := catalog.Build(files, identity)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, node := range pack.Nodes {
		ids = append(ids, node.ID)
	}
	want := []string{"logging", "logging.logging", "logging.logging.zones", "logging.logging.collectors"}
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("catalog node IDs = %v, want %v", ids, want)
	}
}

func TestBuildDecodesMarkdownEscapesAndEntities(t *testing.T) {
	check := strings.Replace(description, "Configuration only.", `\&copy; &copy; \&#169; &#169; \\&copy; &amp;copy; &copy\;
[reference](https://example.com/?escaped=\&copy;&decoded=&copy;)`, 1)
	pack, err := catalog.Build(rulePack(check, nodes), identity)
	if err != nil {
		t.Fatal(err)
	}
	want := catalog.Text{{Type: "paragraph", Content: []catalog.Inline{
		{Type: "text", Text: `&copy; © &#169; © \© &copy; &copy; `},
		{Type: "link", Href: "https://example.com/?escaped=&copy;&decoded=©", Content: []catalog.Inline{
			{Type: "text", Text: "reference"},
		}},
	}}}
	if got := pack.Checks[0].Limits; !reflect.DeepEqual(got, want) {
		t.Errorf("parsed limits = %+v, want %+v", got, want)
	}
}

func TestBuildPreservesAutolinkDestinationAndText(t *testing.T) {
	const url = "https://example.com/docs"
	check := strings.Replace(description, "Configuration only.", "<"+url+">", 1)
	pack, err := catalog.Build(rulePack(check, nodes), identity)
	if err != nil {
		t.Fatal(err)
	}
	want := catalog.Text{{Type: "paragraph", Content: []catalog.Inline{
		{Type: "link", Href: url, Content: []catalog.Inline{{Type: "text", Text: url}}},
	}}}
	if got := pack.Checks[0].Limits; !reflect.DeepEqual(got, want) {
		t.Errorf("parsed limits for <%s> = %+v, want %+v", url, got, want)
	}
}

func TestBuildRejectsMalformedDescriptions(t *testing.T) {
	for _, test := range []struct {
		name, from, to string
		wantLine       string
		want           string
	}{
		{"unknown front matter key", "scope: cluster", "typo: cluster", "4", "unknown field"},
		{"absent title", "title: Installed collectors\n", "", "2", "missing field"},
		{"duplicate key", "scope: cluster", "scope: cluster\nscope: service", "5", "duplicate field"},
		{"wrong scalar type", "presence: false", "presence: never", "5", "must be bool"},
		{"missing meaning", "    meaning: Could not list the collectors.\n", "", "7", "missing field"},
		{"unknown nested field", "    meaning:", "    means:", "10", "unknown field"},
		{"unknown source field", "sources: []", "sources: [{text: Docs, href: 'https://example.com'}]", "11", "unknown field"},
		{"wrong source scheme", "sources: []", "sources: [{text: Docs, url: 'http://example.com'}]", "11", "expected an https"},
		{"inline HTML on second literal line", "when: Read denied.", "when: |\n      Read denied.\n      <img>", "11", "unsupported Markdown inline"},
		{"inline HTML on third folded line", "when: Read denied.", "when: >-\n      Could not\n      list resources\n      after <img>", "12", "unsupported Markdown inline"},
		{"inline HTML after a folded blank line", "when: Read denied.", "when: >-\n      Could not list resources.\n\n      After <img>", "12", "unsupported Markdown inline"},
		{"inline HTML in a more-indented folded line", "when: Read denied.", "when: >2+ # comment\n      Could not list resources.\n        After <img>", "11", "unsupported Markdown inline"},
		{"text before summary", "## What it checks", "Prepended text.\n\n## What it checks", "14", "expected ## What"},
		{"wrong heading order", "## How to check it", "## Another heading", "22", "expected ## How"},
		{"wrong step number", "### 1.", "### 2.", "24", "expected step heading"},
		{"wrong code language", "```bash", "```sh", "26", "expected a fenced bash command"},
		{"unclosed command", "\n```\n", "\n", "26", "expected closing command fence"},
		{"second command", "One line per collector.", "```bash\ntrue\n```\n\nOne line per collector.", "31", "unsupported Markdown block"},
		{"missing shows", "One line per collector.\n", "", "26", "expected Markdown text"},
		{"no steps", "### 1. List the collectors\n\n```bash\nkubectl --context <context> \\\n  get loggingservices.logging.netcracker.com -A\n```\n\nOne line per collector.\n\n", "", "24", "expected at least one step"},
		{"empty limits", "Configuration only.", "", "33", "expected Markdown text"},
		{"extra heading after limits", "Configuration only.", "Configuration only.\n\n### Extra\n\nMore.", "37", "unsupported Markdown block"},
	} {
		t.Run(test.name, func(t *testing.T) {
			check := strings.Replace(description, test.from, test.to, 1)
			_, err := catalog.Build(rulePack(check, nodes), identity)
			wantDiagnostic := descriptionPath + ":" + test.wantLine + ":"
			if check == description || err == nil || !strings.Contains(err.Error(), wantDiagnostic) || !strings.Contains(err.Error(), test.want) {
				t.Errorf("Build with %s = %v, want %q at %s", test.name, err, test.want, wantDiagnostic)
			}
		})
	}
}

func TestBuildRejectsDuplicateValueDescriptions(t *testing.T) {
	check := strings.Replace(description, "sources: []", "  - value: unknown\n"+
		"    status: problem\n"+
		"    when: No collectors found.\n"+
		"    meaning: Installation is missing.\n"+
		"sources: []", 1)
	_, err := catalog.Build(rulePack(check, nodes), identity)
	if err == nil || !strings.Contains(err.Error(), descriptionPath) || !strings.Contains(err.Error(), `duplicate value "unknown"`) {
		t.Errorf("Build with two meanings for unknown = %v, want a duplicate-value diagnostic in %s", err, descriptionPath)
	}
}

func TestBuildRejectsMarkdownOutsideSubset(t *testing.T) {
	for _, test := range []struct {
		name, text string
		line       string
	}{
		{"emphasis", "*italics*", "37"},
		{"image", "![](https://example.com/image.png)", "37"},
		{"raw HTML", "<div>text</div>", "37"},
		{"table", "| Description | Status |\n| --- | --- |\n| text | ok |", "37"},
		{"table with empty leading cell", "| | Status |\n| --- | --- |\n| text | ok |", "37"},
		{"block quote", "> quoted", "37"},
		{"empty block quote", ">", "37"},
		{"code block", "```\ncode\n```", "37"},
		{"insecure scheme", "[link](ftp://example.com)", "37"},
		{"link title", `[hello](https://a.example "my title")`, "37"},
		{"empty link title", `[hello](https://a.example "")`, "37"},
		{"relative link", "[link](/docs)", "37"},
		{"empty link", "[](https://example.com)", "37"},
		{"hard break", "line  \nline", "37"},
		{"nested bold", "**outer __inner__**", "37"},
		{"nested link", "[outer [inner](https://example.com)](https://example.org)", "37"},
		{"nested autolink", "[outer <https://example.com>](https://example.org)", "37"},
		{"reference definition", "[label]: https://example.com", "37"},
		{"empty list item", "-", "37"},
		{"strikethrough", "~~removed~~", "37"},
		{"task list", "- [ ] task", "37"},
		{"inline HTML on wrapped line", "prose on the first line\nfollowed by <img>", "38"},
	} {
		t.Run(test.name, func(t *testing.T) {
			check := strings.Replace(description, "Configuration only.", "Configuration only.\n\n"+test.text, 1)
			_, err := catalog.Build(rulePack(check, nodes), identity)
			want := descriptionPath + ":" + test.line + ":"
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("Build with %q = %v, want a Markdown error at %s", test.text, err, want)
			}
		})
	}
}

func TestBuildRejectsInvalidNodeTree(t *testing.T) {
	const parent = "  - {id: logging.logging, parent: logging, name: Logging}\n"
	undefinedParent := strings.Replace(nodes, parent, "", 1)
	childBeforeParent := undefinedParent + parent
	for _, test := range []struct{ name, tree, want string }{
		{"duplicate node", nodes + "  - {id: logging, parent: null, name: Other}\n", "duplicate node"},
		{"child before parent", childBeforeParent, `parent "logging.logging" must precede node "logging.logging.inputs"`},
		{"undefined parent", undefinedParent, `parent "logging.logging" must precede node "logging.logging.inputs"`},
		{"extra child segment", strings.Replace(nodes, "logging.logging.inputs", "logging.logging.group.inputs", 1), "by one segment"},
		{"missing check node", strings.Replace(nodes, "logging.logging.collectors", "logging.logging.other", 1), "unknown node"},
		{"missing parent field", strings.Replace(nodes, " parent: null,", "", 1), "missing field \"parent\""},
		{"check names non-leaf node", nodes + "  - {id: logging.logging.collectors.other, parent: logging.logging.collectors, name: Other}\n", "must name a leaf"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := catalog.Build(rulePack(description, test.tree), identity)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("Build with %s = %v, want %q", test.name, err, test.want)
			}
		})
	}
}

func TestBuildRejectsRuleFolders(t *testing.T) {
	for _, test := range []struct {
		name, file, want string
	}{
		{"malformed ID", "checks/LOG-001/rule.rego", "invalid check folder name"},
		{"version variant", "checks/log_001/since_15_0_0/rule.rego", "rule variants are not supported yet"},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := rulePack(description, nodes)
			files[test.file] = &fstest.MapFile{Data: []byte("package example")}
			_, err := catalog.Build(files, identity)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("Build with %s = %v, want %q", test.file, err, test.want)
			}
		})
	}
}

func TestBuildRejectsAnIncompleteRuleFolder(t *testing.T) {
	for _, missing := range []string{descriptionPath, "checks/log_001/rule.rego"} {
		t.Run(missing, func(t *testing.T) {
			files := rulePack(description, nodes)
			delete(files, missing)
			_, err := catalog.Build(files, identity)
			if err == nil || !strings.Contains(err.Error(), missing) {
				t.Errorf("Build without %s = %v, want an error naming the missing file", missing, err)
			}
		})
	}
}

func TestBuildRejectsInvalidCatalogIdentity(t *testing.T) {
	invalid := catalog.Identity{ID: identity.ID, Date: "2026-02-30"}
	_, err := catalog.Build(rulePack(description, nodes), invalid)
	if err == nil || !strings.Contains(err.Error(), "/catalog/date") {
		t.Errorf("Build with catalog identity %+v = %v, want schema error at /catalog/date", invalid, err)
	}
}

func rulePack(check, tree string) fstest.MapFS {
	return fstest.MapFS{
		"nodes.yaml":               {Data: []byte(tree)},
		descriptionPath:            {Data: []byte(check)},
		"checks/log_001/rule.rego": {Data: []byte("package checks.log_001\n")},
	}
}

func TestBuildRejectsAFilledPlaceholderInsideQuotes(t *testing.T) {
	const get = "  get loggingservices.logging.netcracker.com -A"
	for _, test := range []struct {
		name, command string
		want          string // empty when Build must accept the command
	}{
		{"in single quotes", "  get loggingservices.logging.netcracker.com -o jsonpath='{.items[?(@.name==\"<name>\")]}'", "step 1 command has <name> inside quotes"},
		{"in double quotes", `  get loggingservices.logging.netcracker.com -l "app=<name>"`, "step 1 command has <name> inside quotes"},
		{"after a closed quote in the same word", `  get loggingservices.logging.netcracker.com -l 'app'=<namespace> -n "<context>"`, "step 1 command has <context> inside quotes"},
		{"outside quotes", "  get loggingservices.logging.netcracker.com -n <namespace> <name> -o jsonpath='{.spec}'", ""},
		{"after an escaped quote", `  get loggingservices.logging.netcracker.com -l app=\'<name>`, ""},
		{"a placeholder the report does not fill", "  get loggingservices.logging.netcracker.com -o jsonpath='{.items[?(@.name==\"<pod>\")]}'", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			check := strings.Replace(description, get, test.command, 1)
			_, err := catalog.Build(rulePack(check, nodes), identity)
			if test.want == "" {
				if check == description || err != nil {
					t.Errorf("Build with command %q = %v, want no error", test.command, err)
				}
				return
			}
			want := descriptionPath + ":28: " + test.want
			if check == description || err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("Build with command %q = %v, want an error containing %q", test.command, err, want)
			}
		})
	}
}

func TestBackendVerificationPrintsOnlyInstallFlags(t *testing.T) {
	pack, err := catalog.Build(rules.Embedded(), catalog.Identity{ID: rules.CatalogID, Date: rules.CatalogDate})
	if err != nil {
		t.Fatal(err)
	}
	var command string
	for _, check := range pack.Checks {
		if check.ID == "MON-020" {
			for _, step := range check.Steps {
				if step.Title == "See which backend it asks for" {
					command = step.Command
				}
			}
		}
	}
	_, projection, found := strings.Cut(command, " -o jsonpath='")
	if !found || !strings.HasSuffix(projection, "'") {
		t.Fatalf("MON-020 install command = %q, want a single-quoted JSONPath", command)
	}
	parser := jsonpath.New("MON-020 install flags").AllowMissingKeys(true)
	if err := parser.Parse(strings.TrimSuffix(projection, "'")); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "Prometheus unset",
			input: `{"victoriametrics":{"vmAgent":{"install":true,"remoteWrite":[{"headers":["Authorization: test-header"]}]},"vmSingle":{"install":false}}}`,
			want:  "VMAgent=true\nVMSingle=false\nPrometheus=\n",
		},
		{
			name:  "VMAgent unset",
			input: `{"victoriametrics":{"vmOperator":{"install":true},"vmSingle":{"install":true}},"prometheus":{"install":false}}`,
			want:  "VMAgent=\nVMSingle=true\nPrometheus=false\n",
		},
		{
			name:  "VMSingle unset",
			input: `{"victoriametrics":{"vmAgent":{"install":false}},"prometheus":{"install":true}}`,
			want:  "VMAgent=false\nVMSingle=\nPrometheus=true\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var spec any
			if err := json.Unmarshal([]byte(tc.input), &spec); err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			if err := parser.Execute(&output, map[string]any{"spec": spec}); err != nil {
				t.Fatal(err)
			}
			if got := output.String(); got != tc.want {
				t.Errorf("MON-020 install command output = %q, want %q", got, tc.want)
			}
		})
	}
}
