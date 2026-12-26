package client

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Block is a top-level Slack Block Kit block. Only rich_text is rendered
// today; other types (section, image, context, etc.) are preserved in the
// JSON representation via raw-bytes round-tripping, and yield empty output
// from RenderBlocks so callers fall back to the message's m.Text
// plain-text fallback.
type Block struct {
	Type     string            `json:"type"`
	BlockID  string            `json:"block_id,omitempty"`
	Elements []json.RawMessage `json:"elements,omitempty"`

	// raw holds the verbatim JSON bytes captured during unmarshal so that
	// non-rich_text blocks (section.text, image.image_url, header.text,
	// etc.) round-trip through the Slack API (and any control-plane JSON
	// envelope) without losing fields the typed struct doesn't model.
	raw json.RawMessage
}

// UnmarshalJSON captures the raw bytes alongside the typed fields so that
// non-rich_text blocks can be re-emitted without loss.
func (b *Block) UnmarshalJSON(data []byte) error {
	b.raw = append(b.raw[:0], data...)
	type alias Block
	return json.Unmarshal(data, (*alias)(b))
}

// MarshalJSON emits the original raw bytes for non-rich_text blocks (which
// carry type-specific fields the struct does not model). For rich_text
// blocks it re-emits via the typed alias; Elements is []json.RawMessage
// so each element's original bytes pass through unchanged, which is what
// preserves the polymorphic "style" field on rich_text_list items and
// inline text runs. RichTextElement.UnmarshalJSON/MarshalJSON are only
// invoked when a caller explicitly unmarshals an individual element.
func (b Block) MarshalJSON() ([]byte, error) {
	if b.Type != "rich_text" && len(b.raw) > 0 {
		return b.raw, nil
	}
	type alias Block
	return json.Marshal(alias(b))
}

// RichTextElement is one element inside a rich_text block. The zero value
// plus the non-nil Elements signal a container (rich_text_section,
// rich_text_list, rich_text_preformatted, rich_text_quote). Otherwise the
// element is an inline primitive (text, link, user, channel, emoji,
// broadcast, usergroup, date).
type RichTextElement struct {
	Type     string            `json:"type"`
	Elements []json.RawMessage `json:"elements,omitempty"`

	// rich_text_list fields (only populated when Type == "rich_text_list")
	ListStyle string `json:"-"` // "bullet" | "ordered" — populated from polymorphic "style"
	Indent    int    `json:"indent,omitempty"`
	Offset    int    `json:"offset,omitempty"`
	Border    int    `json:"border,omitempty"`

	// inline element fields
	Text        string `json:"text,omitempty"`
	URL         string `json:"url,omitempty"`
	UserID      string `json:"user_id,omitempty"`
	ChannelID   string `json:"channel_id,omitempty"`
	Name        string `json:"name,omitempty"`      // emoji name
	Range       string `json:"range,omitempty"`     // broadcast: here|channel|everyone
	Timestamp   int64  `json:"timestamp,omitempty"` // date element (unix seconds)
	Format      string `json:"format,omitempty"`    // date format (not interpreted — Fallback/RFC3339 used instead)
	Fallback    string `json:"fallback,omitempty"`  // date fallback text
	UsergroupID string `json:"usergroup_id,omitempty"`

	TextStyle *RichTextStyle `json:"-"` // populated from polymorphic "style"
}

// RichTextStyle captures inline text formatting flags on a "text" element.
type RichTextStyle struct {
	Bold   bool `json:"bold,omitempty"`
	Italic bool `json:"italic,omitempty"`
	Code   bool `json:"code,omitempty"`
	Strike bool `json:"strike,omitempty"`
}

// UnmarshalJSON handles the "style" field's polymorphism: rich_text_list
// uses a string ("bullet"|"ordered"), inline text uses an object of
// boolean flags. Everything else is unmarshaled via the standard rules
// after stripping "style" out to avoid the default unmarshaler choking.
func (e *RichTextElement) UnmarshalJSON(data []byte) error {
	type alias RichTextElement
	aux := struct {
		*alias
		Style json.RawMessage `json:"style,omitempty"`
	}{alias: (*alias)(e)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if len(aux.Style) == 0 {
		return nil
	}
	trimmed := strings.TrimLeft(string(aux.Style), " \t\n\r")
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(aux.Style, &s); err != nil {
			return err
		}
		e.ListStyle = s
		return nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var ts RichTextStyle
		if err := json.Unmarshal(aux.Style, &ts); err != nil {
			return err
		}
		e.TextStyle = &ts
	}
	return nil
}

// MarshalJSON round-trips the polymorphic style field so the marshal
// path preserves whichever variant was on the wire.
func (e RichTextElement) MarshalJSON() ([]byte, error) {
	type alias RichTextElement
	aux := struct {
		alias
		Style interface{} `json:"style,omitempty"`
	}{alias: alias(e)}
	switch {
	case e.ListStyle != "":
		aux.Style = e.ListStyle
	case e.TextStyle != nil:
		aux.Style = e.TextStyle
	}
	return json.Marshal(aux)
}

// RenderBlocks walks top-level blocks and returns plain text suitable for
// slck's text output. Returns "" if blocks is empty or no block yields
// output. Handles rich_text along with the common Block Kit surface
// types (section, header, context, actions, image, video). Buttons and
// menu options that open a URL, and images, print as Markdown links, so the
// reader can follow what a person would click or look at. Safe to call with
// a nil resolver.
func RenderBlocks(blocks []Block, resolver *UserResolver) string {
	return renderBlocks(blocks, resolver, true)
}

// renderBlocks is RenderBlocks, with links off for the form Slack's own text
// fallback takes: a button as "<label> button" and an image as its alt text,
// without URLs, overflow menus or section accessories.
func renderBlocks(blocks []Block, resolver *UserResolver, links bool) string {
	if len(blocks) == 0 {
		return ""
	}
	var rendered []string
	for _, b := range blocks {
		var piece string
		switch b.Type {
		case "rich_text":
			piece = strings.TrimRight(renderRichText(b.Elements, resolver, 0), "\n")
		case "section":
			piece = renderSectionBlock(b.raw, links)
		case "header":
			piece = renderHeaderBlock(b.raw)
		case "context":
			piece = renderContextBlock(b.raw)
		case "actions":
			piece = renderActionsBlock(b.raw, links)
		case "image":
			piece = renderImageBlock(b.raw, links)
		case "video":
			piece = renderVideoBlock(b.raw)
		default:
			// divider and unknown types — drop.
		}
		if piece != "" {
			rendered = append(rendered, piece)
		}
	}
	return strings.Join(rendered, "\n")
}

// blockText is the shape of a {type, text, emoji?} text object embedded
// in many block types (section.text, header.text, context.elements[], etc.).
type blockText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func renderSectionBlock(raw json.RawMessage, links bool) string {
	var s struct {
		Text      *blockText      `json:"text"`
		Fields    []blockText     `json:"fields"`
		Accessory json.RawMessage `json:"accessory"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	var pieces []string
	if s.Text != nil && strings.TrimSpace(s.Text.Text) != "" {
		pieces = append(pieces, s.Text.Text)
	}
	if line := joinFieldTexts(s.Fields); line != "" {
		pieces = append(pieces, line)
	}
	if links && len(s.Accessory) > 0 {
		if line := renderAccessory(s.Accessory); line != "" {
			pieces = append(pieces, line)
		}
	}
	return strings.Join(pieces, "\n")
}

// renderAccessory renders the one element beside a section's text: an image,
// or a button or menu as an actions block would show it.
func renderAccessory(raw json.RawMessage) string {
	var e actionElement
	if err := json.Unmarshal(raw, &e); err != nil {
		return ""
	}
	if e.Type == "image" {
		return renderImageBlock(raw, true)
	}
	return strings.Join(e.render(true), " ")
}

func joinFieldTexts(fields []blockText) string {
	var parts []string
	for _, f := range fields {
		if t := strings.TrimSpace(f.Text); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " · ")
}

func renderHeaderBlock(raw json.RawMessage) string {
	var s struct {
		Text *blockText `json:"text"`
	}
	if err := json.Unmarshal(raw, &s); err != nil || s.Text == nil {
		return ""
	}
	return strings.TrimSpace(s.Text.Text)
}

func renderContextBlock(raw json.RawMessage) string {
	var s struct {
		Elements []struct {
			Type    string `json:"type"`
			Text    string `json:"text"`
			AltText string `json:"alt_text"`
		} `json:"elements"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	var parts []string
	for _, e := range s.Elements {
		switch e.Type {
		case "plain_text", "mrkdwn":
			if t := strings.TrimSpace(e.Text); t != "" {
				parts = append(parts, t)
			}
		case "image":
			if alt := strings.TrimSpace(e.AltText); alt != "" {
				parts = append(parts, alt)
			}
		}
	}
	return strings.Join(parts, " ")
}

// actionElement is an interactive element: a button, or a menu whose
// options can each open a URL.
type actionElement struct {
	Type    string          `json:"type"`
	Text    json.RawMessage `json:"text"`
	URL     string          `json:"url"`
	Options []struct {
		Text *blockText `json:"text"`
		URL  string     `json:"url"`
	} `json:"options"`
}

// render returns the element's label and, with links, each option of an
// overflow menu, which has no label of its own. Other menus' options are
// choices to submit rather than content, so they stay out.
func (e actionElement) render(links bool) []string {
	var parts []string
	add := func(label, url string) {
		label = strings.TrimSpace(label)
		switch {
		case label == "":
		case !links:
			parts = append(parts, label+" button")
		case url != "":
			parts = append(parts, "["+label+"]("+url+")")
		default:
			parts = append(parts, "["+label+"]")
		}
	}
	var text blockText
	if json.Unmarshal(e.Text, &text) == nil {
		add(text.Text, e.URL)
	}
	if links && e.Type == "overflow" {
		for _, o := range e.Options {
			if o.Text != nil {
				add(o.Text.Text, o.URL)
			}
		}
	}
	return parts
}

func renderActionsBlock(raw json.RawMessage, links bool) string {
	var s struct {
		Elements []actionElement `json:"elements"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	var parts []string
	for _, e := range s.Elements {
		parts = append(parts, e.render(links)...)
	}
	return strings.Join(parts, " ")
}

func renderImageBlock(raw json.RawMessage, links bool) string {
	var s struct {
		AltText   string     `json:"alt_text"`
		Title     *blockText `json:"title"`
		ImageURL  string     `json:"image_url"`
		SlackFile struct {
			ID string `json:"id"`
		} `json:"slack_file"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	alt := strings.TrimSpace(s.AltText)
	title := ""
	if s.Title != nil {
		title = strings.TrimSpace(s.Title.Text)
	}
	label := alt
	if label == "" {
		label = title
	}
	if !links {
		return label
	}
	// The title is what Slack shows above the image; the alt text says what
	// the image is. Print both unless one already says the other.
	if title != "" && alt != "" {
		switch {
		case strings.Contains(title, alt):
			label = title
		case !strings.Contains(alt, title):
			label = alt + " (" + title + ")"
		}
	}
	switch {
	case s.ImageURL != "":
		if label == "" {
			label = "image"
		}
		return "![" + label + "](" + s.ImageURL + ")"
	case s.SlackFile.ID != "":
		return strings.TrimSpace(label + " (file " + s.SlackFile.ID + ")")
	}
	return label
}

func renderVideoBlock(raw json.RawMessage) string {
	var s struct {
		Title       *blockText `json:"title"`
		Description *blockText `json:"description"`
		AltText     string     `json:"alt_text"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	var pieces []string
	if s.Title != nil {
		if t := strings.TrimSpace(s.Title.Text); t != "" {
			pieces = append(pieces, t)
		}
	}
	if s.Description != nil {
		if t := strings.TrimSpace(s.Description.Text); t != "" {
			pieces = append(pieces, t)
		}
	}
	if len(pieces) > 0 {
		return strings.Join(pieces, "\n")
	}
	return strings.TrimSpace(s.AltText)
}

// renderRichText walks the sub-elements of a rich_text block.
func renderRichText(raws []json.RawMessage, resolver *UserResolver, baseIndent int) string {
	var out strings.Builder
	for _, raw := range raws {
		var el RichTextElement
		if err := json.Unmarshal(raw, &el); err != nil {
			continue
		}
		switch el.Type {
		case "rich_text_section":
			inline := renderInline(el.Elements, resolver)
			if inline == "" {
				// Skip empty sections (all inline elements unknown) so they
				// don't emit blank indented lines in thread's multi-line view.
				continue
			}
			out.WriteString(inline)
			out.WriteString("\n")
		case "rich_text_preformatted":
			// Preformatted blocks strip inline styles — markdown markers
			// inside a fenced code block would render as literal text in
			// downstream consumers.
			inline := strings.TrimRight(renderInlineRaw(el.Elements, resolver), "\n")
			if inline == "" {
				continue
			}
			out.WriteString("```\n")
			out.WriteString(inline)
			out.WriteString("\n```\n")
		case "rich_text_quote":
			body := renderInline(el.Elements, resolver)
			if body == "" {
				// Skip quotes with no renderable content so we don't emit
				// a phantom "> " line from the Split(\"\", \"\\n\") edge.
				continue
			}
			for _, line := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
				out.WriteString("> ")
				out.WriteString(line)
				out.WriteString("\n")
			}
		case "rich_text_list":
			indent := strings.Repeat("  ", baseIndent+el.Indent)
			start := el.Offset
			// Track rendered items separately from the loop index so that
			// skipped items (malformed JSON or empty body) don't leave
			// numbering gaps in ordered lists.
			rendered := 0
			for _, itemRaw := range el.Elements {
				var item RichTextElement
				if err := json.Unmarshal(itemRaw, &item); err != nil {
					continue
				}
				body := renderInline(item.Elements, resolver)
				if body == "" {
					continue
				}
				out.WriteString(indent)
				if el.ListStyle == "ordered" {
					fmt.Fprintf(&out, "%d. ", start+rendered+1)
				} else {
					out.WriteString("- ")
				}
				out.WriteString(body)
				out.WriteString("\n")
				rendered++
			}
		default:
			// Unknown sub-block type — drop silently.
		}
	}
	return out.String()
}

// renderInlineRaw is like renderInline but strips inline text styles, for
// use inside rich_text_preformatted where markdown markers would render as
// literal text rather than formatting.
func renderInlineRaw(raws []json.RawMessage, resolver *UserResolver) string {
	return renderInlineWithStyle(raws, resolver, false)
}

// renderInline walks the inline elements of a rich_text_section.
func renderInline(raws []json.RawMessage, resolver *UserResolver) string {
	return renderInlineWithStyle(raws, resolver, true)
}

func renderInlineWithStyle(raws []json.RawMessage, resolver *UserResolver, applyStyles bool) string {
	var out strings.Builder
	for _, raw := range raws {
		var el RichTextElement
		if err := json.Unmarshal(raw, &el); err != nil {
			continue
		}
		switch el.Type {
		case "text":
			if applyStyles {
				out.WriteString(applyTextStyle(el.Text, el.TextStyle))
			} else {
				out.WriteString(el.Text)
			}
		case "link":
			if el.Text != "" {
				fmt.Fprintf(&out, "[%s](%s)", el.Text, el.URL)
			} else {
				fmt.Fprintf(&out, "<%s>", el.URL)
			}
		case "user":
			name := resolver.Resolve(el.UserID)
			fmt.Fprintf(&out, "@%s", name)
		case "channel":
			fmt.Fprintf(&out, "<#%s>", el.ChannelID)
		case "emoji":
			fmt.Fprintf(&out, ":%s:", el.Name)
		case "broadcast":
			fmt.Fprintf(&out, "@%s", el.Range)
		case "usergroup":
			fmt.Fprintf(&out, "<!subteam^%s>", el.UsergroupID)
		case "date":
			if el.Fallback != "" {
				out.WriteString(el.Fallback)
			} else if el.Timestamp > 0 {
				out.WriteString(time.Unix(el.Timestamp, 0).UTC().Format(time.RFC3339))
			}
			// Slack's date-format token language ({date_num}, {date}, etc.)
			// is intentionally not interpreted — Format is read for JSON
			// round-tripping but ignored during rendering.
		default:
			// Unknown inline element — drop silently so fall-back to
			// m.Text can win if every element is unknown.
		}
	}
	return out.String()
}

func applyTextStyle(s string, style *RichTextStyle) string {
	if style == nil || s == "" {
		return s
	}
	if style.Code {
		s = "`" + s + "`"
	}
	if style.Bold {
		s = "**" + s + "**"
	}
	if style.Italic {
		s = "*" + s + "*"
	}
	if style.Strike {
		s = "~~" + s + "~~"
	}
	return s
}
