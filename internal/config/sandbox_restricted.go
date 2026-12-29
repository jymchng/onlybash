package config

// RestrictedSandbox is the command sandbox of a --restricted run that may use
// bash. It is on whatever the settings say, nothing leaves it, and a run does
// not start where there is none. The administrator's settings and --settings
// can only make it stricter; of the person's own file only what it closes counts.
// network is whether one of those two opens the network.
func RestrictedSandbox(flag *Settings) (_ *SandboxSettings, network bool, _ error) {
	own, managed, err := sandboxLayers(settleTries)
	if err != nil {
		return nil, false, err
	}
	out := &SandboxSettings{Mode: sandboxWorkspaceWrite}
	if managed != nil {
		out = out.under(managed)
	}
	if flag != nil && flag.Sandbox != nil {
		out = out.tightened(flag.Sandbox)
	}
	s, no, yes := *out, false, true
	if own != nil {
		if modeRank(own.Mode) > modeRank(s.Mode) {
			s.Mode = own.Mode
		}
		s.Filesystem.DenyRead = appendNew(append([]string{}, s.Filesystem.DenyRead...), own.Filesystem.DenyRead...)
		s.Filesystem.DenyWrite = appendNew(append([]string{}, s.Filesystem.DenyWrite...), own.Filesystem.DenyWrite...)
		s.hides(out, own)
	}
	s.AllowUnsandboxed, s.FailIfUnavailable, s.implied = &no, &yes, false
	s.Network = SandboxNetwork{}
	network = ManagedOnly().SandboxNetworkOn()
	if flag != nil && flag.SandboxNetwork != nil {
		network = *flag.SandboxNetwork
	}
	return &s, network, nil
}
