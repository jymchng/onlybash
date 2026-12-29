package mcp

// Channels, as Claude Code has them in its research preview: a server with the
// capability claude/channel sends messages from outside, such as a chat or a
// webhook, with notifications/claude/channel.

import "encoding/json"

const (
	channelCapability   = "claude/channel"
	channelNotification = "notifications/claude/channel"
)

// ChannelMessage is what a server sent.
type ChannelMessage struct {
	Content string            `json:"content"`
	Meta    map[string]string `json:"meta"`
}

// Channel says why the server is no channel, "" when it is one.
func (l *Live) Channel() string {
	var extra map[string]json.RawMessage
	_ = json.Unmarshal(l.client.has["experimental"], &extra)
	switch {
	case extra[channelCapability] == nil:
		return "the server does not have the capability " + channelCapability
	case l.client.modern.Load():
		return "the server speaks a version of MCP without such messages; MCP_PROTOCOL_NEGOTIATION=legacy asks for the earlier one"
	}
	return ""
}

// Listen gives the server's channel messages to fn from now on, in place of an
// earlier fn for id. What came before is lost, as in Claude Code. fn must not
// wait. stop ends it.
func (l *Live) Listen(id string, fn func(ChannelMessage)) (stop func()) {
	c := l.client
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.listeners == nil {
		c.listeners = map[string]func(ChannelMessage){}
	}
	c.listeners[id] = fn
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.listeners, id)
	}
}

func (c *Client) channelMessage(params any) {
	raw, _ := json.Marshal(params)
	var p struct {
		Content string                     `json:"content"`
		Meta    map[string]json.RawMessage `json:"meta"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	msg := ChannelMessage{Content: p.Content, Meta: map[string]string{}}
	for k, v := range p.Meta {
		var s string
		if json.Unmarshal(v, &s) == nil {
			msg.Meta[k] = s
		}
	}
	c.mu.Lock()
	var tell []func(ChannelMessage)
	for _, fn := range c.listeners {
		tell = append(tell, fn)
	}
	c.mu.Unlock()
	for _, fn := range tell {
		fn(msg)
	}
}
