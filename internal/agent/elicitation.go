package agent

import (
	"encoding/json"
	"fmt"
	"math"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"my-codex/internal/design"
	"my-codex/internal/kit"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type elicitationForm struct {
	ServerName, Message, URL, Error string
	Fields                          []elicitationField
}

type elicitationOption struct {
	Value   string `json:"const"`
	Title   string `json:"title"`
	Checked bool   `json:"-"`
}

type elicitationField struct {
	ID                               string `json:"-"`
	Type, Title, Description, Format string
	Default                          json.RawMessage
	Enum, EnumNames                  []string
	OneOf                            []elicitationOption
	Items                            struct {
		Enum  []string
		AnyOf []elicitationOption
	}
	Minimum, Maximum                         *float64
	MinLength, MaxLength, MinItems, MaxItems *int
	Required                                 bool   `json:"-"`
	Text                                     string `json:"-"`
}

func parseElicitation(raw json.RawMessage) (*elicitationForm, error) {
	var p struct {
		ServerName, Mode, Message, URL string
		RequestedSchema                struct {
			Properties map[string]elicitationField
			Required   []string
		}
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	f := &elicitationForm{ServerName: p.ServerName, Message: p.Message, URL: p.URL}
	if p.Mode == "url" {
		link, err := url.Parse(p.URL)
		if err != nil || link.Hostname() == "" || link.User != nil || link.Scheme != "https" && link.Scheme != "http" {
			return nil, fmt.Errorf("invalid elicitation URL")
		}
		return f, nil
	}
	if p.Mode != "" && p.Mode != "form" {
		return nil, fmt.Errorf("unsupported elicitation mode %q", p.Mode)
	}
	keys := make([]string, 0, len(p.RequestedSchema.Properties))
	for key := range p.RequestedSchema.Properties {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		field := p.RequestedSchema.Properties[key]
		field.ID, field.Required = key, slices.Contains(p.RequestedSchema.Required, key)
		if field.Title == "" {
			field.Title = key
		}
		switch field.Type {
		case "boolean":
			field.OneOf = []elicitationOption{{Value: "true", Title: "是"}, {Value: "false", Title: "否"}}
		case "array":
			field.Enum, field.OneOf = field.Items.Enum, field.Items.AnyOf
		case "string", "number", "integer":
		default:
			return nil, fmt.Errorf("unsupported form field type %q", field.Type)
		}
		for i, value := range field.Enum {
			title := value
			if i < len(field.EnumNames) {
				title = field.EnumNames[i]
			}
			field.OneOf = append(field.OneOf, elicitationOption{Value: value, Title: title})
		}
		if field.Type == "array" {
			var selected []string
			_ = json.Unmarshal(field.Default, &selected)
			for i := range field.OneOf {
				field.OneOf[i].Checked = slices.Contains(selected, field.OneOf[i].Value)
			}
		} else if len(field.Default) != 0 && string(field.Default) != "null" {
			if field.Type == "string" {
				_ = json.Unmarshal(field.Default, &field.Text)
			} else {
				field.Text = string(field.Default)
			}
		}
		f.Fields = append(f.Fields, field)
	}
	return f, nil
}

func (f *elicitationForm) content() (map[string]any, error) {
	out := make(map[string]any)
	for _, field := range f.Fields {
		invalid := fmt.Errorf("请检查「%s」的值", field.Title)
		text := field.Text
		if field.Type == "array" {
			values := make([]string, 0)
			for _, opt := range field.OneOf {
				if opt.Checked {
					values = append(values, opt.Value)
				}
			}
			if len(values) == 0 && !field.Required {
				continue
			}
			if field.MinItems != nil && len(values) < *field.MinItems ||
				field.MaxItems != nil && len(values) > *field.MaxItems {
				return nil, invalid
			}
			out[field.ID] = values
			continue
		}
		if text == "" {
			if field.Required {
				return nil, invalid
			}
			continue
		}
		switch field.Type {
		case "boolean":
			out[field.ID] = text == "true"
		case "number", "integer":
			n, err := strconv.ParseFloat(text, 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) ||
				field.Type == "integer" && math.Trunc(n) != n ||
				field.Minimum != nil && n < *field.Minimum ||
				field.Maximum != nil && n > *field.Maximum {
				return nil, invalid
			}
			out[field.ID] = n
		case "string":
			length := utf8.RuneCountInString(text)
			if field.MinLength != nil && length < *field.MinLength ||
				field.MaxLength != nil && length > *field.MaxLength {
				return nil, invalid
			}
			var err error
			switch field.Format {
			case "email":
				_, err = mail.ParseAddress(text)
			case "uri":
				_, err = url.ParseRequestURI(text)
			case "date":
				_, err = time.Parse(time.DateOnly, text)
			case "date-time":
				_, err = time.Parse(time.RFC3339, text)
			}
			if err != nil {
				return nil, invalid
			}
			out[field.ID] = text
		}
	}
	return out, nil
}

func (a *App) elicitationCard(ap *Approval) {
	c := ui.Current()
	f := ap.Form
	ui.Text(f.Message).Style(s.FontSize(13), s.TextColor(design.Ink))
	if f.URL != "" {
		kit.QuietButton(f.URL, a.action(func() { c.OpenURL(f.URL) }))
	}
	ui.ScrollView().Style(s.MaxHeight(235)).Children(func() {
		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			for i := range f.Fields {
				field := &f.Fields[i]
				ui.Column().Key(field.ID).Style(s.Gap(3), s.Width(s.Fill)).Children(func() {
					title := field.Title
					if field.Required {
						title += "（必填）"
					}
					ui.Text(title).Style(s.FontSize(12), s.FontWeight(600))
					if field.Description != "" {
						ui.Text(field.Description).Style(s.FontSize(11.5), s.TextColor(design.Muted))
					}
					switch {
					case field.Type == "array":
						for i := range field.OneOf {
							opt := &field.OneOf[i]

							checked := ui.NewSignal(opt.Checked)
							ui.Watch(checked.Get, func(v, _ bool) { opt.Checked = v })
							ui.Checkbox(checked, opt.Title)
						}
					case len(field.OneOf) > 0:
						for _, opt := range field.OneOf {
							a.settingsRadio(opt.Title, "", field.Text == opt.Value, func() { field.Text = opt.Value })
						}
					default:

						ui.TextInput(a.inputSignal(&field.Text)).Style(s.Width(s.Percent(100))).Label(strings.TrimSpace(field.Title))
					}
				})
			}
		})
	})

	if f.Error != "" {
		ui.Text(f.Error).Style(s.FontSize(12), s.TextColor(design.RedInk))
	}
	ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
		kit.PillButton("拒绝", false, a.action(func() { a.answer(ap, "decline") }))
		kit.PillButton("确认", true, a.action(func() { a.answer(ap, "accept") }))
	})
}
