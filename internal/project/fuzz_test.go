package project

import (
	"bytes"
	"strings"
	"testing"
)

// FuzzMarkerSplice checks that only the declared body crosses from the live
// file into the new skeleton, even with CRLF, blank lines and non-UTF8 bytes.
func FuzzMarkerSplice(f *testing.F) {
	f.Add("header\n", "\tcustom\r\n", "footer")
	f.Add("", "", "")
	f.Add("# weld:extra:begin", "\xff", "\n")
	f.Fuzz(func(t *testing.T, prefix, body, suffix string) {
		if len(prefix)+len(body)+len(suffix) > 16384 {
			return
		}
		const begin = "\n# weld:slot:begin\n"
		const end = "\n# weld:slot:end\n"
		skeleton := []byte(prefix + begin + "default" + end + suffix)
		live := []byte("old" + begin + body + end + "old")
		got, orphans, err := SpliceMarkerRegions(skeleton, live)
		// Arbitrary embedded markers also exercise the malformed-input parser,
		// but only an unambiguous single slot has this exact expected result.
		if strings.Contains(prefix+body+suffix, "weld:") {
			return
		}
		if err != nil || len(orphans) != 0 || string(got) != prefix+begin+body+end+suffix {
			t.Fatalf("splice changed bytes outside the slot or lost the live body: %v", err)
		}
	})
}

// FuzzMergeIdentity exercises the three conflict-free identities of Merge3.
func FuzzMergeIdentity(f *testing.F) {
	f.Add([]byte("a\na\nb\n"), []byte("a\nb\na"))
	f.Add([]byte{}, []byte("\r\n"))
	f.Fuzz(func(t *testing.T, base, edit []byte) {
		if len(base)+len(edit) > 8192 || bytes.Count(base, []byte("\n"))+bytes.Count(edit, []byte("\n")) > 256 {
			return
		}
		want := bytes.Clone(edit)
		if len(want) > 0 && want[len(want)-1] != '\n' {
			want = append(want, '\n')
		}
		for _, pair := range [][2][]byte{{base, edit}, {edit, base}, {edit, edit}} {
			merged, ok := Merge3(base, pair[0], pair[1])
			if !ok || merged.Conflicts != 0 || !bytes.Equal(merged.Content, want) {
				t.Fatal("one-sided or identical edits did not merge cleanly")
			}
		}
	})
}
