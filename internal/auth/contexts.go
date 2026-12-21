package auth

import "slices"

// Hosts lists the hosts lazygh can switch to with :ctx (AUTH-FR-06): current and every host gh
// has credentials for, in canonical form, without duplicates and sorted. Entries that are not
// valid hosts (ParseHost) are left out rather than reported, so one broken entry in gh's config
// doesn't hide the others and can never be connected to.
func (r Resolver) Hosts(current string) []string {
	var raw []string
	if r.GHKnownHosts != nil {
		raw = r.GHKnownHosts()
	}
	hosts := make([]string, 0, len(raw)+1)
	for _, h := range append(raw, current) {
		if canonical, err := ParseHost(h); err == nil && canonical != "" {
			hosts = append(hosts, canonical)
		}
	}
	slices.Sort(hosts)
	return slices.Compact(hosts)
}

// ResolveSwitch returns credentials for host after lazygh started on startHost. LAZYGH_TOKEN
// belongs to the host lazygh started on: for any other host only gh's per-host sources are
// tried, so switching contexts never sends that token to a host it wasn't meant for.
func (r Resolver) ResolveSwitch(host, startHost string) (Credentials, error) {
	return r.resolve(host, host == startHost)
}
