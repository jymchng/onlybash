package model

// place is where a provider's requests go. Two gateways that speak the same
// API are two places: what one says about a model says nothing of the other.
type place interface{ config() ProviderConfig }

func (a *Anthropic) config() ProviderConfig { return a.cfg }
func (o *OpenAI) config() ProviderConfig    { return o.cfg }
func (o *Responses) config() ProviderConfig { return o.cfg }
func (c *Codex) config() ProviderConfig     { return c.cfg }

// PlaceKey is the key of name's Lessons at p.
func PlaceKey(p Provider, name string) string {
	switch at := p.(type) {
	case nil:
		return name
	case place:
		return visionKey(at.config(), name)
	default:
		return p.Name() + "/" + name
	}
}

// DisplayName is the name that the person gave p.
func DisplayName(p Provider) string {
	if at, ok := p.(place); ok && at.config().Name != "" {
		return at.config().Name
	}
	return p.Name()
}
