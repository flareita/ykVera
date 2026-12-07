// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package mount

import "testing"

const attachOut = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>system-entities</key>
	<array>
		<dict>
			<key>content-hint</key>
			<string>EF57347C-0000-11AA-AA11-00306543ECAC</string>
			<key>dev-entry</key>
			<string>/dev/disk5s1</string>
			<key>mount-point</key>
			<string>/Volumes/Secret</string>
			<key>potentially-mountable</key>
			<true/>
		</dict>
		<dict>
			<key>dev-entry</key>
			<string>/dev/disk5</string>
			<key>potentially-mountable</key>
			<false/>
		</dict>
	</array>
</dict>
</plist>`

func TestParseEntities(t *testing.T) {
	es, err := parseEntities([]byte(attachOut))
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 2 || es[0].Dev != "/dev/disk5" || es[1].MountPoint != "/Volumes/Secret" {
		t.Fatalf("%+v", es)
	}
}
