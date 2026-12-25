package deepseek

import (
	"context"
	"fmt"
	"slices"

	"my-codex/internal/codex"
)

// Model values are opaque. DSH groups choices by provider and only
// advertises the current model's reasoning settings.
type choice struct {
	Name, Value, Description string
	Options                  []choice
}
type option struct {
	ID, CurrentValue string
	Options          []choice
}

func (o option) choices() []choice {
	var out []choice
	for _, v := range o.Options {
		if v.Options == nil {
			out = append(out, v)
			continue
		}
		for _, child := range v.Options {
			child.Name = v.Name + " / " + child.Name
			out = append(out, child)
		}
	}
	return out
}
func find(options []option, id string) option {
	for _, o := range options {
		if o.ID == id {
			return o
		}
	}
	return option{}
}
func (c *Client) publishModels(id string, options []option) {
	model, effort := find(options, "model"), find(options, "reasoning_effort")
	var models []codex.Model
	for _, v := range model.choices() {
		m := codex.Model{ID: v.Value, Model: v.Value, DisplayName: v.Name, Description: v.Description, IsDefault: v.Value == model.CurrentValue}
		if m.IsDefault {
			m.DefaultEffort = effort.CurrentValue
			for _, e := range effort.choices() {
				m.Efforts = append(m.Efforts, codex.ReasoningEffort{Effort: e.Value, Description: e.Description})
			}
		}
		models = append(models, m)
	}
	c.mu.Lock()
	c.models = models
	c.mu.Unlock()
	c.emit("agent/models", params{"threadId": id, "models": models, "model": model.CurrentValue, "effort": effort.CurrentValue})
}

func (c *Client) configure(ctx context.Context, id, sid string, opts codex.TurnOptions) error {
	for _, setting := range []struct{ name, value string }{{"model", opts.Model}, {"reasoning_effort", opts.Effort}} {
		o := find(c.sessions[id], setting.name)
		// Empty is a real ACP value only for models offering provider default.
		if setting.value == "" && (setting.name == "model" || opts.Model == "") {
			continue
		}
		if setting.value == o.CurrentValue {
			continue
		}
		if !slices.ContainsFunc(o.choices(), func(v choice) bool { return v.Value == setting.value }) {
			if setting.value == "" {
				continue
			}
			c.publishModels(id, c.sessions[id])
			return fmt.Errorf("DeepSeek 不支持该选项 %s，请重新选择", setting.name)
		}
		var res session
		if err := c.conn.Call(ctx, "session/set_config_option", params{"sessionId": sid, "configId": setting.name, "value": setting.value}, &res); err != nil {
			return err
		}
		c.sessions[id] = res.ConfigOptions
	}
	c.publishModels(id, c.sessions[id])
	return nil
}
