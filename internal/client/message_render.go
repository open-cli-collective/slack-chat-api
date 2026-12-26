package client

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

// MentionResolver is the renderer's only I/O boundary. *UserResolver
// satisfies it; the renderer is otherwise pure given a nil or fake resolver.
type MentionResolver interface {
	Resolve(userID string) string
	ResolveMentions(text string) string
}

// MessageContent is the readable surface of a Slack message that the
// renderer walks. Search results and channel history both populate it.
type MessageContent struct {
	Text        string
	Blocks      []Block
	Attachments []Attachment
	Files       []File
}

// RenderedMessage is the renderer's output. PreserveNewlines is true when
// the body came from a richer surface (blocks/attachments/files); callers
// that flatten plain-text in compact views should leave PreserveNewlines
// content alone.
type RenderedMessage struct {
	Body             string
	PreserveNewlines bool
}

// Attachment is the legacy pre-Block-Kit message attachment shape. Only
// the readable fields are typed; the rest round-trips via raw bytes so
// marshal/unmarshal preserves unknown fields the typed struct doesn't
// model (color, mrkdwn_in, callback_id, image_url, actions, ts, etc.).
type Attachment struct {
	Pretext    string            `json:"pretext,omitempty"`
	Title      string            `json:"title,omitempty"`
	Text       string            `json:"text,omitempty"`
	Fallback   string            `json:"fallback,omitempty"`
	AuthorName string            `json:"author_name,omitempty"`
	Footer     string            `json:"footer,omitempty"`
	Fields     []AttachmentField `json:"fields,omitempty"`
	Blocks     []Block           `json:"blocks,omitempty"`

	raw json.RawMessage
}

// AttachmentField is one entry in attachment.fields[].
type AttachmentField struct {
	Title string `json:"title,omitempty"`
	Value string `json:"value,omitempty"`
	Short bool   `json:"short,omitempty"`
}

// UnmarshalJSON captures the raw bytes alongside the typed fields so that
// attachments with fields outside the typed struct can be re-emitted
// without loss.
func (a *Attachment) UnmarshalJSON(data []byte) error {
	a.raw = append(a.raw[:0], data...)
	type alias Attachment
	return json.Unmarshal(data, (*alias)(a))
}

// MarshalJSON emits the original raw bytes when available so unmodeled
// fields survive an unmarshal/marshal cycle. Falls back to the typed
// alias for attachments built in code (no raw captured).
func (a Attachment) MarshalJSON() ([]byte, error) {
	if len(a.raw) > 0 {
		return a.raw, nil
	}
	type alias Attachment
	return json.Marshal(alias(a))
}

// RenderMessage produces a token-dense plain-text rendering of a Slack
// message's readable surfaces. Walks blocks, attachments, then files.
// Falls back to mention-resolved Text when no richer surface yields
// content. Top-level Text is prepended when the richer surfaces rendered
// content but Text isn't a duplicate of any individual rendered piece.
func RenderMessage(c MessageContent, resolver MentionResolver) RenderedMessage {
	pieces := renderPieces(c, resolver, true)
	if len(pieces) == 0 {
		body := c.Text
		if resolver != nil {
			body = resolver.ResolveMentions(c.Text)
		}
		return RenderedMessage{Body: body, PreserveNewlines: false}
	}

	richer := strings.Join(pieces, "\n")
	resolvedText := c.Text
	if resolver != nil {
		resolvedText = resolver.ResolveMentions(c.Text)
	}

	if strings.TrimSpace(resolvedText) != "" &&
		!textDuplicatesAnyPiece(resolvedText, pieces) &&
		!textSummarizesPieces(resolvedText, renderPieces(c, resolver, false)) {
		return RenderedMessage{Body: resolvedText + "\n" + richer, PreserveNewlines: true}
	}
	return RenderedMessage{Body: richer, PreserveNewlines: true}
}

// renderPieces renders each richer surface that has content: blocks,
// attachments, then files. links is passed on to renderBlocks.
func renderPieces(c MessageContent, resolver MentionResolver, links bool) []string {
	pieces := make([]string, 0, 3)
	for _, rendered := range []string{
		renderBlocksWithResolver(c.Blocks, resolver, links),
		renderAttachments(c.Attachments, resolver, links),
		renderFilesText(c.Files),
	} {
		if rendered = resolveMentions(rendered, resolver); rendered != "" {
			pieces = append(pieces, rendered)
		}
	}
	return pieces
}

// generatedSummarySuffix ends the text Slack writes itself for a message that
// has interactive blocks and was posted without text. The rest of that text
// repeats the blocks on one line.
const generatedSummarySuffix = ", with interactive elements"

// emojiPattern matches an emoji as a :shortcode: or as the character.
var emojiPattern = regexp.MustCompile(`:[a-z0-9_+'-]+:|[\p{So}\p{Sk}\x{FE0F}\x{200D}]`)

// textSummarizesPieces reports whether text is what Slack writes itself for a
// message posted without any: the blocks' labels, without URLs. pieces are
// rendered that way too. Slack may write as the character an emoji
// that the block has as a :shortcode:, so the two are compared without emoji.
func textSummarizesPieces(text string, pieces []string) bool {
	summary, interactive := strings.CutSuffix(strings.TrimSpace(text), generatedSummarySuffix)
	if !interactive {
		return textDuplicatesAnyPiece(text, pieces)
	}
	plain := make([]string, len(pieces))
	for i, p := range pieces {
		plain[i] = emojiPattern.ReplaceAllString(p, "")
	}
	summary = emojiPattern.ReplaceAllString(summary, "")
	return strings.TrimSpace(summary) != "" && textDuplicatesAnyPiece(summary, plain)
}

// textDuplicatesAnyPiece reports whether text matches (after whitespace
// normalization) the rendering of any single richer piece OR the
// newline-joined aggregate. Per-piece comparison handles the common
// Block-Kit fallback case where text mirrors blocks while attachments
// add separate content; aggregate comparison handles the multi-block
// case where Slack's text fallback is the joined rendering of every
// block.
func textDuplicatesAnyPiece(text string, pieces []string) bool {
	keys := dupKeys(text)
	if keys[0] == "" {
		return true
	}
	candidates := make([]string, 0, len(pieces)+1)
	candidates = append(candidates, pieces...)
	for _, p := range append(candidates, strings.Join(pieces, "\n")) {
		for _, k := range dupKeys(p) {
			if k == keys[0] || k == keys[1] {
				return true
			}
		}
	}
	return false
}

// dupKeys is what textDuplicatesAnyPiece compares: s with its whitespace
// normalized and its style markers left out, as written and with the three
// characters Slack escapes unescaped. The text field writes styles in
// mrkdwn (*bold*, _italic_, ~strike~) while rich text renders in Markdown
// (**bold**, *italic*, ~~strike~~), so the same styled message would
// otherwise never match its blocks and print twice. The text field and
// mrkdwn pieces escape <, > and &, and rich text carries them as typed, so
// a match on either form counts, including an entity someone typed.
func dupKeys(s string) [2]string {
	strip := func(s string) string {
		s = linkKey(s)
		return normalizeWhitespace(strings.Map(func(r rune) rune {
			if strings.ContainsRune("*_~`", r) {
				return -1
			}
			return r
		}, s))
	}
	return [2]string{strip(s), strip(strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(s))}
}

var (
	// A link has a scheme, which also keeps Slack's <@U...>, <#C...> and
	// <!...> tokens out.
	mrkdwnLink = regexp.MustCompile(`<([a-zA-Z][a-zA-Z0-9+.-]*:[^|>\s]+)\|([^>]*)>`)
	mrkdwnBare = regexp.MustCompile(`<([a-zA-Z][a-zA-Z0-9+.-]*:[^|>\s]+)>`)
	// The URL may hold one level of balanced parentheses, as Wikipedia's do.
	markdownLink = regexp.MustCompile(`\[([^\]]*)\]\(([a-zA-Z][a-zA-Z0-9+.-]*:(?:[^()\s]|\([^()\s]*\))+)\)`)
)

// linkKey writes each link as its label and its URL, so the text field's
// mrkdwn link (<url|label>) and rich text's Markdown one ([label](url))
// compare alike.
func linkKey(s string) string {
	s = mrkdwnLink.ReplaceAllString(s, "$2 $1")
	s = mrkdwnBare.ReplaceAllString(s, "$1")
	return markdownLink.ReplaceAllString(s, "$1 $2")
}

// LinkLabels shortens each labeled link to its label, for one-line views cut
// to a few dozen characters, where a URL would use up the line. A link
// without a label keeps its URL.
func LinkLabels(s string) string {
	for _, link := range []struct {
		pattern    *regexp.Regexp
		label, url int
	}{{mrkdwnLink, 2, 1}, {markdownLink, 1, 2}} {
		s = link.pattern.ReplaceAllStringFunc(s, func(match string) string {
			groups := link.pattern.FindStringSubmatch(match)
			if label := groups[link.label]; strings.TrimSpace(label) != "" {
				return label
			}
			return groups[link.url]
		})
	}
	return s
}

func normalizeWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// resolveMentions runs s through the resolver's mention substitution if a
// resolver is supplied. Rich-text user elements are resolved during their
// own rendering, but plain-text section/attachment/file fields can still
// carry raw `<@U…>` literals; this is the post-pass that catches them.
// Safe with nil/empty.
func resolveMentions(s string, resolver MentionResolver) string {
	if s == "" || resolver == nil {
		return s
	}
	return resolver.ResolveMentions(s)
}

// renderBlocksWithResolver bridges the MentionResolver interface to the
// existing *UserResolver-typed RenderBlocks. nil resolver passes through.
func renderBlocksWithResolver(blocks []Block, resolver MentionResolver, links bool) string {
	if ur, ok := resolver.(*UserResolver); ok {
		return renderBlocks(blocks, ur, links)
	}
	// Either nil or a non-UserResolver implementation. RenderBlocks today
	// is parameterized on *UserResolver, but the only methods it invokes
	// are nil-safe. Pass nil through; future tests using a fake resolver
	// can call RenderBlocks directly.
	return renderBlocks(blocks, nil, links)
}

func renderAttachments(atts []Attachment, resolver MentionResolver, links bool) string {
	if len(atts) == 0 {
		return ""
	}
	var rendered []string
	for _, a := range atts {
		if r := renderAttachment(a, resolver, links); r != "" {
			rendered = append(rendered, r)
		}
	}
	return strings.Join(rendered, "\n")
}

func renderAttachment(a Attachment, resolver MentionResolver, links bool) string {
	var pieces []string
	addTrimmed := func(s string) {
		if t := strings.TrimSpace(s); t != "" {
			pieces = append(pieces, t)
		}
	}

	addTrimmed(a.Pretext)
	addTrimmed(a.AuthorName)
	addTrimmed(a.Title)
	addTrimmed(a.Text)

	if line := renderAttachmentFields(a.Fields); line != "" {
		pieces = append(pieces, line)
	}

	if blocks := renderBlocksWithResolver(a.Blocks, resolver, links); blocks != "" {
		pieces = append(pieces, blocks)
	}

	addTrimmed(a.Footer)

	if len(pieces) == 0 {
		// Fallback only when nothing else from the attachment rendered.
		return strings.TrimSpace(a.Fallback)
	}
	return strings.Join(pieces, "\n")
}

func renderAttachmentFields(fields []AttachmentField) string {
	if len(fields) == 0 {
		return ""
	}
	var parts []string
	for _, f := range fields {
		title := strings.TrimSpace(f.Title)
		value := strings.TrimSpace(f.Value)
		switch {
		case title != "" && value != "":
			parts = append(parts, title+": "+value)
		case value != "":
			parts = append(parts, value)
		case title != "":
			parts = append(parts, title)
		}
	}
	return strings.Join(parts, " · ")
}

// plainTextSnippetCap caps the rendered length of file.plain_text bodies
// so search tables don't blow up when a snippet contains a large file.
const plainTextSnippetCap = 1024

func renderFilesText(files []File) string {
	if len(files) == 0 {
		return ""
	}
	var rendered []string
	for _, f := range files {
		if r := renderFileText(f); r != "" {
			rendered = append(rendered, r)
		}
	}
	return strings.Join(rendered, "\n")
}

func renderFileText(f File) string {
	var pieces []string
	if f.InitialComment != nil {
		if c := strings.TrimSpace(f.InitialComment.Comment); c != "" {
			pieces = append(pieces, c)
		}
	}
	if pt := strings.TrimSpace(f.PlainText); pt != "" {
		pieces = append(pieces, capRunes(pt, plainTextSnippetCap))
	}

	if len(pieces) > 0 {
		return strings.Join(pieces, "\n")
	}

	// Fallback label: title → name → id. A file with no textual content
	// still appears as "file: <name>" so the message isn't silently
	// invisible.
	for _, label := range []string{f.Title, f.Name, f.ID} {
		if label = strings.TrimSpace(label); label != "" {
			return "file: " + label
		}
	}
	return ""
}

// capRunes truncates s to at most n runes, appending an ellipsis marker
// when truncation occurred. Rune-safe so multi-byte characters aren't
// split mid-sequence.
func capRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return string(runes[:n]) + "…"
}
