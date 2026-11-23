package main

import "testing"

func TestClientPrincipal(t *testing.T) {
	var self identity
	self.Node.Name, self.Node.StableID = "mac.local.ts.net.", "mac"
	self.Node.User, self.UserProfile.ID, self.UserProfile.LoginName = 1, 1, "owner"
	phone := self
	phone.Node.StableID = "phone"
	for _, tc := range []struct {
		name, tailnet string
		tags          []string
		want          string
	}{
		{"untagged owner phone", "local", nil, ""},
		{"client", "local", []string{clientTag}, clientTag},
		{"unrelated tag", "local", []string{"tag:server"}, ""},
		{"shared foreign node with same tag", "foreign", []string{clientTag}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer := phone
			peer.Node.Name, peer.Node.Tags = "phone."+tc.tailnet+".ts.net.", tc.tags
			if len(tc.tags) > 0 {
				peer.UserProfile.LoginName = "tagged-devices"
			}
			if got := principal(peer, self); got != tc.want {
				t.Fatalf("principal = %q; want %q", got, tc.want)
			}
		})
	}
}
