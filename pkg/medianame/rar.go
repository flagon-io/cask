package medianame

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The classic sequence ends at .z99 after the initial .rar. This is also
// the synthetic namespace the decoder sees for numbered sets.
const MaxRARVolumes = 1 + 9*100

var numberedRAR = regexp.MustCompile(`(?i)\.part([0-9]+)\.rar$`)
var classicRAR = regexp.MustCompile(`(?i)\.[r-z][0-9]{2}$`)

// RARFirst distinguishes potential starting volumes from continuations.
func RARFirst(name string) (start, volume bool) {
	if classicRAR.MatchString(name) {
		return false, true
	}
	if !strings.HasSuffix(strings.ToLower(name), ".rar") {
		return false, false
	}
	if m := numberedRAR.FindStringSubmatch(name); m != nil {
		return strings.TrimLeft(m[1], "0") == "1", true
	}
	return true, true
}

// RARVolume derives only sibling filenames in a contiguous set. Index zero
// denotes the initial .rar or .part01.rar named by the download client.
func RARVolume(first string, index int) string {
	if start, _ := RARFirst(first); !start || index < 0 || index >= MaxRARVolumes {
		return ""
	}
	if index == 0 {
		return first
	}
	if m := numberedRAR.FindStringSubmatchIndex(first); m != nil {
		n := strconv.Itoa(index + 1)
		return first[:m[2]] + strings.Repeat("0", max(0, m[3]-m[2]-len(n))) + n + first[m[3]:]
	}
	n := index - 1
	return first[:len(first)-3] + fmt.Sprintf("%c%02d", first[len(first)-3]+byte(n/100), n%100)
}
