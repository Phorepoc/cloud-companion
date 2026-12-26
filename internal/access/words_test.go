// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package access

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The web app, the Android app and the docs name the same kinds and levels as the server, each level with the same words.
func TestTheSameWordsEverywhere(t *testing.T) {
	read := func(p string) string {
		b, err := os.ReadFile("../../" + p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	web := read("web/src/access.ts")
	android := read("android-client/app/src/main/java/com/bompotis/cloudcompanion/api/Access.kt")
	docs := read("docs/access.md")
	line := regexp.MustCompile(`(?m)^\s*\{ id: '(\w+)', label: '([^']+)', levels: \{ (.*) \} \},$`)
	level := regexp.MustCompile(`(\w+): '([^']+)'`)
	rows := line.FindAllStringSubmatch(web, -1)
	if len(rows) != len(Kinds()) {
		t.Fatalf("the web app has %d kinds, the server %d", len(rows), len(Kinds()))
	}
	for i, r := range rows {
		id, label := r[1], r[2]
		var levels, words []string
		for _, l := range level.FindAllStringSubmatch(r[3], -1) {
			levels, words = append(levels, l[1]), append(words, l[2])
		}
		var want []string
		for _, l := range Kind(id).Levels() {
			want = append(want, string(l))
		}
		if strings.Join(levels, " ") != strings.Join(want, " ") {
			t.Errorf("%s: the web app offers %v, the server knows %v", id, levels, want)
		}
		kt := regexp.MustCompile(`Kind\("` + id + `", "` + label + `", .*\n`).FindString(android)
		row := regexp.MustCompile(`(?m)^\| \*\*` + label + `\*\* \|.*$`).FindString(docs)
		for _, w := range words {
			if !strings.Contains(kt, `"`+w+`"`) {
				t.Errorf("%s: the Android app doesn't say %q", id, w)
			}
			if !strings.Contains(row, "| "+w+" |") {
				t.Errorf("%s: docs/access.md doesn't say %q", id, w)
			}
		}
		if i > 0 && strings.Index(android, `Kind("`+id+`"`) < strings.Index(android, `Kind("`+rows[i-1][1]+`"`) {
			t.Errorf("%s: another order in the Android app", id)
		}
	}
}
