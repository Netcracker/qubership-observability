package catalog

import (
	"bytes"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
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
	scalarLines []scalarLine
	nested      map[*ast.Link]int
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
	fence, ok := node.(*ast.CodeBlock)
	if !ok || fence.CodeBlockKind != ast.CodeBlockKindFenced || md.line(node) != "```bash" {
		return "", md.at(node).errorf("expected a fenced bash command")
	}
	end := fence.Pos() + len("```bash\n")
	if lines := fence.Value.Segments(); len(lines) > 0 {
		end = lines[len(lines)-1].Stop
	}
	if end > len(md.source) || strings.TrimSpace(string(bytes.SplitN(md.source[end:], []byte("\n"), 2)[0])) != "```" {
		return "", md.at(node).errorf("expected closing command fence")
	}
	command := fence.Value.Str(md.source)
	if strings.TrimSpace(command) == "" {
		return "", md.at(node).errorf("command is empty")
	}
	return strings.TrimSuffix(command, "\n"), nil
}

func (md markdown) blocks(first, stop ast.Node, loc location) (Text, error) {
	var blocks Text
	for node := first; node != stop; node = node.NextSibling() {
		switch n := node.(type) {
		case *ast.Paragraph:
			content, err := md.inlines(n, false, false)
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, Block{Type: "paragraph", Content: content})
		case *ast.List:
			ordered := n.IsOrdered()
			block := Block{Type: "list", Ordered: &ordered}
			for item := n.FirstChild(); item != nil; item = item.NextSibling() {
				if _, ok := extension.TaskStatusOf(item); ok {
					return nil, md.at(item).errorf("task lists are unsupported")
				}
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
			inline = Inline{Type: "text", Text: n.Value.Value(md.source)}
			if n.SoftLineBreak() {
				inline.Text += " "
			}
		case *ast.CodeSpan:
			inline = Inline{Type: "code", Text: n.Value.Value(md.source)}
		case *ast.Emphasis:
			return nil, md.at(n).errorf("only non-nested bold emphasis is supported")
		case *ast.Strong:
			if bold {
				return nil, md.at(n).errorf("only non-nested bold emphasis is supported")
			}
			content, err := md.inlines(n, true, link)
			if err != nil {
				return nil, err
			}
			inline = Inline{Type: "bold", Content: content}
		case *ast.Link:
			// An explicitly empty title still has a source position.
			if n.Title.Index() != (text.Index{}) || !n.Title.IsEmpty() {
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
			inline = Inline{Type: "link", Href: n.Destination.Value(md.source), Content: content}
		case *ast.AutoLink:
			if link {
				return nil, md.at(n).errorf("links cannot contain links")
			}
			inline = Inline{Type: "link", Href: n.Destination.Str(md.source), Content: []Inline{{Type: "text", Text: n.Label.Str(md.source)}}}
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
		if pos := current.Pos(); pos >= 0 {
			return pos
		}
	}
	return len(md.source)
}

func (md markdown) line(node ast.Node) string {
	if node == nil {
		return ""
	}
	offset := md.offset(node)
	start := bytes.LastIndexByte(md.source[:offset], '\n') + 1
	return strings.TrimRight(string(bytes.SplitN(md.source[start:], []byte("\n"), 2)[0]), " \t")
}

func parseMarkdown(loc location, source []byte, scalarLines []scalarLine) (markdown, ast.Node, error) {
	md := markdown{loc: loc, source: source, scalarLines: scalarLines, nested: map[*ast.Link]int{}}
	// Use CommonMark's parser order with a link parser that detects rejected nested links.
	p := parser.New(
		parser.WithDefaultParsers(false),
		parser.WithBlockParsers(
			util.Prioritized[parser.BlockParser](parser.NewSetextHeadingParser(), 100),
			util.Prioritized[parser.BlockParser](parser.NewThematicBreakParser(), 200),
			util.Prioritized[parser.BlockParser](parser.NewListParser(), 300),
			util.Prioritized[parser.BlockParser](parser.NewListItemParser(), 400),
			util.Prioritized[parser.BlockParser](parser.NewCodeBlockParser(), 500),
			util.Prioritized[parser.BlockParser](parser.NewATXHeadingParser(), 600),
			util.Prioritized[parser.BlockParser](parser.NewFencedCodeBlockParser(), 700),
			util.Prioritized[parser.BlockParser](parser.NewBlockquoteParser(), 800),
			util.Prioritized[parser.BlockParser](parser.NewHTMLBlockParser(), 900),
			util.Prioritized[parser.BlockParser](parser.NewParagraphParser(), 1000),
		),
		parser.WithInlineParsers(
			util.Prioritized[parser.InlineParser](parser.NewCodeSpanParser(), 100),
			util.Prioritized[parser.InlineParser](catalogLinkParser{parser.NewLinkParser(), &md}, 200),
			util.Prioritized[parser.InlineParser](parser.NewAutoLinkParser(), 300),
			util.Prioritized[parser.InlineParser](parser.NewRawHTMLParser(), 400),
			util.Prioritized[parser.InlineParser](parser.NewEmphasisParser(), 500),
		),
		parser.WithParagraphTransformers(util.Prioritized(parser.LinkReferenceParagraphTransformer, 100)),
		parser.WithExtensions(extension.NewTableParser(), extension.NewStrikethroughParser(), extension.NewTaskListItemParser()),
	)
	root := p.Parse(source)
	err := ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering && node.Kind() == ast.KindLinkReferenceDefinition {
			return ast.WalkStop, md.at(node).errorf("link reference definitions are unsupported")
		}
		return ast.WalkContinue, nil
	})
	return md, root, err
}

type catalogLinkParser struct {
	parser.InlineParser
	md *markdown
}

func (p catalogLinkParser) Parse(parent ast.Node, reader text.Reader, pc parser.Context) ast.Node {
	line, segment := reader.PeekLine()
	if bytes.HasPrefix(line, []byte("](")) && pc.IsInLinkLabel() {
		p.markNestedLink(parent, segment.Start)
	}
	return p.InlineParser.Parse(parent, reader, pc)
}

func (p catalogLinkParser) CloseBlock(parent ast.Node, reader text.Reader, pc parser.Context) {
	if closer, ok := p.InlineParser.(parser.CloseBlocker); ok {
		closer.CloseBlock(parent, reader, pc)
	}
}

func (p catalogLinkParser) markNestedLink(parent ast.Node, closeOffset int) {
	// Goldmark leaves an outer link label as text if the label already contains a link.
	// Parse the destination with a plain label to distinguish nested syntax from literal brackets.
	var inner *ast.Link
	for node := parent.LastChild(); node != nil; node = node.PreviousSibling() {
		if link, ok := node.(*ast.Link); ok {
			inner = link
		}
		if _, textNode := node.(*ast.Text); textNode {
			continue
		}
		start := node.Pos()
		if start < 0 || start >= closeOffset || p.md.source[start] != '[' || node.Kind() == ast.KindLink {
			continue
		}
		if inner != nil {
			probe := append([]byte("[label"), p.md.source[closeOffset:]...)
			root := parser.New().Parse(probe)
			if paragraph := root.FirstChild(); paragraph != nil {
				if _, ok := paragraph.FirstChild().(*ast.Link); ok {
					p.md.nested[inner] = start
				}
			}
		}
		return
	}
}
