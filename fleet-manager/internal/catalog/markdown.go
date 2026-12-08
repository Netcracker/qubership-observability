package catalog

import (
	"bufio"
	"bytes"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	goldmarkhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

type Text []Block

type Block struct {
	Type    string   `json:"type"`
	Content []Inline `json:"content,omitempty"`
	Ordered *bool    `json:"ordered,omitempty"`
	Items   []Text   `json:"items,omitempty"`
}

type Inline struct {
	Type    string   `json:"type"`
	Text    string   `json:"text,omitempty"`
	Href    string   `json:"href,omitempty"`
	Content []Inline `json:"content,omitempty"`
}

type markdown struct {
	loc         location
	source      []byte
	starts      map[ast.Node]int
	scalarLines []scalarLine
	nested      map[ast.Node]int
}

var stepHeading = regexp.MustCompile(`^### ([1-9][0-9]*)\. (\S.*)$`)

func readBody(check *Check, loc location, source []byte) error {
	md, root, err := parseMarkdown(loc, source, nil)
	if err != nil {
		return err
	}
	summary := root.FirstChild()
	if !md.isHeading(summary, "## What it checks") {
		return md.at(summary).errorf("expected ## What it checks")
	}
	next := nextHeading(summary)
	check.Summary, err = md.blocks(summary.NextSibling(), next, md.at(summary))
	if err != nil {
		return err
	}
	if !md.isHeading(next, "## How to check it") {
		return md.at(next).errorf("expected ## How to check it")
	}
	next = next.NextSibling()
	for index := 1; !md.isHeading(next, "## Limits"); index++ {
		title := stepHeading.FindStringSubmatch(md.line(next))
		if next == nil || next.Kind() != ast.KindHeading || title == nil || title[1] != strconv.Itoa(index) {
			return md.at(next).errorf("expected step heading ### %d. Title", index)
		}
		commandNode := next.NextSibling()
		command, err := md.command(commandNode)
		if err != nil {
			return err
		}
		if placeholder, offset := quotedPlaceholder(command); offset >= 0 {
			// The command starts on the line after the opening fence.
			loc := md.at(commandNode)
			loc.line += 1 + strings.Count(command[:offset], "\n")
			return loc.errorf("step %d command has %s inside quotes; the report fills it with a single-quoted shell word, so put it outside the quotes", index, placeholder)
		}
		next = nextHeading(next)
		shows, err := md.blocks(commandNode.NextSibling(), next, md.at(commandNode))
		if err != nil {
			return err
		}
		check.Steps = append(check.Steps, Step{Title: title[2], Command: command, Shows: shows})
	}
	if len(check.Steps) == 0 {
		return md.at(next).errorf("expected at least one step under ## How to check it")
	}
	check.Limits, err = md.blocks(next.NextSibling(), nil, md.at(next))
	return err
}

func nextHeading(node ast.Node) ast.Node {
	for next := node.NextSibling(); next != nil; next = next.NextSibling() {
		if next.Kind() == ast.KindHeading {
			return next
		}
	}
	return nil
}

func (md markdown) isHeading(node ast.Node, expected string) bool {
	return node != nil && node.Kind() == ast.KindHeading && md.line(node) == expected
}

// filledPlaceholder matches the placeholders that the report fills in a step's command.
var filledPlaceholder = regexp.MustCompile(`<(?:context|namespace|name)>`)

// quotedPlaceholder returns the first placeholder of command that the report fills and
// that stands inside single or double quotes, and its byte offset. The offset is -1 when
// there is none. Quoting follows the POSIX shell: a backslash outside single quotes
// escapes the next character, and nothing inside single quotes is special.
//
// The report fills such a placeholder with one single-quoted shell word, which inside
// quotes would end the quoted string or put literal quotes into it.
func quotedPlaceholder(command string) (string, int) {
	quoted := make([]bool, len(command))
	var quote byte
	for i := 0; i < len(command); i++ {
		c := command[i]
		switch {
		case quote != '\'' && c == '\\':
			quoted[i] = quote != 0
			i++
			if i < len(command) {
				quoted[i] = quote != 0
			}
			continue
		case quote == 0 && (c == '\'' || c == '"'):
			quote = c
		case quote != 0 && c == quote:
			quote = 0
		}
		quoted[i] = quote != 0
	}
	for _, match := range filledPlaceholder.FindAllStringIndex(command, -1) {
		if quoted[match[0]] {
			return command[match[0]:match[1]], match[0]
		}
	}
	return "", -1
}

func (md markdown) command(node ast.Node) (string, error) {
	fence, ok := node.(*ast.FencedCodeBlock)
	if !ok || md.line(node) != "```bash" {
		return "", md.at(node).errorf("expected a fenced bash command")
	}
	var command strings.Builder
	end := md.starts[node] + len("```bash\n")
	for segment := range fence.Lines().Len() {
		line := fence.Lines().At(segment)
		command.Write(line.Value(md.source))
		end = line.Stop
	}
	if end > len(md.source) || strings.TrimSpace(string(bytes.SplitN(md.source[end:], []byte("\n"), 2)[0])) != "```" {
		return "", md.at(node).errorf("expected closing command fence")
	}
	if strings.TrimSpace(command.String()) == "" {
		return "", md.at(node).errorf("command is empty")
	}
	return strings.TrimSuffix(command.String(), "\n"), nil
}

func (md markdown) blocks(first, stop ast.Node, loc location) (Text, error) {
	var blocks Text
	for node := first; node != stop; node = node.NextSibling() {
		switch n := node.(type) {
		case *ast.Paragraph, *ast.TextBlock:
			content, err := md.inlines(n, false, false)
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, Block{Type: "paragraph", Content: content})
		case *ast.List:
			ordered := n.IsOrdered()
			block := Block{Type: "list", Ordered: &ordered}
			for item := n.FirstChild(); item != nil; item = item.NextSibling() {
				children, err := md.blocks(item.FirstChild(), nil, md.at(item))
				if err != nil {
					return nil, err
				}
				block.Items = append(block.Items, children)
			}
			blocks = append(blocks, block)
		default:
			return nil, md.at(node).errorf("unsupported Markdown block %s", node.Kind())
		}
	}
	if len(blocks) == 0 {
		return nil, loc.errorf("expected Markdown text")
	}
	return blocks, nil
}

func (md markdown) inlines(parent ast.Node, bold, link bool) ([]Inline, error) {
	var inlines []Inline
	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		inline := Inline{}
		switch n := node.(type) {
		case *ast.Text:
			if n.HardLineBreak() {
				return nil, md.at(n).errorf("hard line breaks are unsupported")
			}
			inline = Inline{Type: "text", Text: markdownLiteral(n.Value(md.source))}
			if n.SoftLineBreak() {
				inline.Text += " "
			}
		case *ast.CodeSpan:
			var code strings.Builder
			for child := n.FirstChild(); child != nil; child = child.NextSibling() {
				code.WriteString(strings.ReplaceAll(string(child.(*ast.Text).Value(md.source)), "\n", " "))
			}
			inline = Inline{Type: "code", Text: code.String()}
		case *ast.Emphasis:
			if n.Level != 2 || bold {
				return nil, md.at(n).errorf("only non-nested bold emphasis is supported")
			}
			content, err := md.inlines(n, true, link)
			if err != nil {
				return nil, err
			}
			inline = Inline{Type: "bold", Content: content}
		case *ast.Link:
			if n.Title != nil {
				return nil, md.at(n).errorf("link titles are unsupported")
			}
			if offset, nested := md.nested[n]; nested {
				return nil, md.atOffset(offset).errorf("links cannot contain links")
			}
			if link {
				return nil, md.at(n).errorf("links cannot contain links")
			}
			content, err := md.inlines(n, bold, true)
			if err != nil {
				return nil, err
			}
			inline = Inline{Type: "link", Href: markdownLiteral(n.Destination), Content: content}
		case *ast.AutoLink:
			if link {
				return nil, md.at(n).errorf("links cannot contain links")
			}
			inline = Inline{Type: "link", Href: string(n.URL(md.source)), Content: []Inline{{Type: "text", Text: string(n.Label(md.source))}}}
		default:
			return nil, md.at(node).errorf("unsupported Markdown inline %s", node.Kind())
		}

		if inline.Type == "link" && !webURL(inline.Href, false) {
			return nil, md.at(node).errorf("expected an http or https link, got %q", inline.Href)
		}
		if inline.Type == "text" {
			if inline.Text == "" {
				continue
			}
			if len(inlines) > 0 && inlines[len(inlines)-1].Type == "text" {
				inlines[len(inlines)-1].Text += inline.Text
				continue
			}
		}
		inlines = append(inlines, inline)
	}
	if len(inlines) == 0 {
		return nil, md.at(parent).errorf("expected non-empty inline content")
	}
	return inlines, nil
}

func webURL(href string, httpsOnly bool) bool {
	if !strings.HasPrefix(href, "https://") && (httpsOnly || !strings.HasPrefix(href, "http://")) {
		return false
	}
	u, err := url.Parse(href)
	return err == nil && u.Hostname() != ""
}

func markdownLiteral(data []byte) string {
	var escaped strings.Builder
	writer := bufio.NewWriter(&escaped)
	goldmarkhtml.DefaultWriter.Write(writer, data)
	_ = writer.Flush() // A strings.Builder write always succeeds.
	return html.UnescapeString(escaped.String())
}

func (md markdown) at(node ast.Node) location {
	return md.atOffset(md.offset(node))
}

func (md markdown) atOffset(offset int) location {
	loc := md.loc
	if md.scalarLines == nil {
		loc.line += bytes.Count(md.source[:offset], []byte("\n"))
		return loc
	}
	for _, line := range md.scalarLines {
		if line.offset > offset {
			break
		}
		loc.line = line.line
	}
	return loc
}

func (md markdown) offset(node ast.Node) int {
	for current := node; current != nil; current = current.Parent() {
		if start, ok := md.nodeStart(current); ok {
			return start
		}
	}
	return len(md.source)
}

func (md markdown) nodeStart(node ast.Node) (int, bool) {
	if start, ok := md.starts[node]; ok {
		return start, true
	}
	if n, ok := node.(*ast.Text); ok {
		return n.Segment.Start, true
	}
	if node.Type() == ast.TypeBlock && node.Lines().Len() != 0 {
		return node.Lines().At(0).Start, true
	}
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		if start, ok := md.nodeStart(child); ok {
			return start, true
		}
	}
	return 0, false
}

func (md markdown) line(node ast.Node) string {
	start := md.offset(node)
	return strings.TrimRight(string(bytes.SplitN(md.source[start:], []byte("\n"), 2)[0]), " \t")
}

func parseMarkdown(loc location, source []byte, scalarLines []scalarLine) (markdown, ast.Node, error) {
	md := markdown{loc: loc, source: source, scalarLines: scalarLines, starts: map[ast.Node]int{}, nested: map[ast.Node]int{}}
	blocks := parser.DefaultBlockParsers()
	for i, entry := range blocks {
		blocks[i].Value = blockPosition{entry.Value.(parser.BlockParser), md.starts}
	}
	inlines := parser.DefaultInlineParsers()
	for i, entry := range inlines {
		inlines[i].Value = inlinePosition{entry.Value.(parser.InlineParser), &md}
	}
	var reference *location
	transform := util.Prioritized(referenceDefinitions{md, &reference}, 100)
	p := parser.NewParser(
		parser.WithBlockParsers(blocks...),
		parser.WithInlineParsers(inlines...),
		parser.WithParagraphTransformers(transform),
	)
	gm := goldmark.New(goldmark.WithParser(p), goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList))
	root := gm.Parser().Parse(text.NewReader(source))
	if reference != nil {
		return md, nil, reference.errorf("link reference definitions are unsupported")
	}
	return md, root, nil
}

type referenceDefinitions struct {
	md    markdown
	found **location
}

func (p referenceDefinitions) Transform(node *ast.Paragraph, reader text.Reader, pc parser.Context) {
	count := node.Lines().Len()
	if count == 0 {
		return
	}
	start := node.Lines().At(0).Start
	parser.LinkReferenceParagraphTransformer.Transform(node, reader, pc)
	if node.Lines().Len() != count && *p.found == nil {
		loc := p.md.atOffset(start)
		*p.found = &loc
	}
}

type blockPosition struct {
	parser.BlockParser
	starts map[ast.Node]int
}

func (p blockPosition) Open(parent ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	_, segment := reader.PeekLine()
	node, state := p.BlockParser.Open(parent, reader, pc)
	if node != nil {
		p.starts[node] = segment.Start
	}
	return node, state
}

type inlinePosition struct {
	parser.InlineParser
	md *markdown
}

func (p inlinePosition) Parse(parent ast.Node, reader text.Reader, pc parser.Context) ast.Node {
	line, segment := reader.PeekLine()
	if slices.Contains(p.Trigger(), byte('[')) && bytes.HasPrefix(line, []byte("](")) && pc.IsInLinkLabel() {
		p.markNestedLink(parent, segment.Start)
	}
	node := p.InlineParser.Parse(parent, reader, pc)
	if node != nil {
		p.md.starts[node] = segment.Start
	}
	return node
}

func (p inlinePosition) CloseBlock(parent ast.Node, reader text.Reader, pc parser.Context) {
	if closer, ok := p.InlineParser.(parser.CloseBlocker); ok {
		closer.CloseBlock(parent, reader, pc)
	}
}

func (p inlinePosition) markNestedLink(parent ast.Node, closeOffset int) {
	// Goldmark leaves an outer link label as text if the label already contains a link.
	// Parse the destination with a plain label to distinguish nested syntax from literal brackets.
	var inner *ast.Link
	for node := parent.LastChild(); node != nil; node = node.PreviousSibling() {
		if link, ok := node.(*ast.Link); ok {
			inner = link
		}
		start, tracked := p.md.starts[node]
		if !tracked || node.Type() != ast.TypeInline || p.md.source[start] != '[' || node.Kind() == ast.KindLink {
			continue
		}
		if inner != nil {
			probe := append([]byte("[label"), p.md.source[closeOffset:]...)
			root := goldmark.DefaultParser().Parse(text.NewReader(probe))
			if paragraph := root.FirstChild(); paragraph != nil {
				if _, ok := paragraph.FirstChild().(*ast.Link); ok {
					p.md.nested[inner] = start
				}
			}
		}
		return
	}
}
