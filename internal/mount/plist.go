// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package mount

import (
	"encoding/xml"
	"errors"
	"io"
	"sort"
	"strings"
)

// Entity is one entry of hdiutil's "system-entities" array.
type Entity struct {
	Dev        string
	MountPoint string
}

// parseEntities extracts dev-entry/mount-point pairs from `hdiutil attach -plist`
// output. It only understands the flat key/string dicts hdiutil emits for entities.
func parseEntities(doc []byte) ([]Entity, error) {
	d := xml.NewDecoder(strings.NewReader(string(doc)))
	d.Strict = false
	var (
		out   []Entity
		cur   *Entity
		depth int // dict nesting depth
		key   string
		text  strings.Builder
	)
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			text.Reset()
			if t.Name.Local == "dict" {
				depth++
				if depth == 2 { // entity dicts live inside the top-level dict's array
					cur = &Entity{}
				}
			}
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			switch t.Name.Local {
			case "key":
				key = strings.TrimSpace(text.String())
			case "string":
				if cur != nil {
					v := strings.TrimSpace(text.String())
					switch key {
					case "dev-entry":
						cur.Dev = v
					case "mount-point":
						cur.MountPoint = v
					}
				}
				key = ""
			case "dict":
				if depth == 2 && cur != nil && cur.Dev != "" {
					out = append(out, *cur)
				}
				if depth == 2 {
					cur = nil
				}
				depth--
			default:
				key = ""
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("hdiutil reported no devices")
	}
	// Whole disk first (/dev/disk4 before /dev/disk4s1).
	sort.Slice(out, func(i, j int) bool { return len(out[i].Dev) < len(out[j].Dev) })
	return out, nil
}
