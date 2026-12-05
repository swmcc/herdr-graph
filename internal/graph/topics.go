package graph

import (
	"sort"
	"strings"
	"unicode"
)

const resumedTopic = "resumed-session"

// maxTopics keeps the graph readable when many titles share words.
const maxTopics = 12

var stopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`the and for with from into onto that this these those what when where which while
		how why who are was were been being have has had not but can could should would will just than then them they
		you your our out off over under about after before again all any each few more most other some such only own same
		too very new add fix use using set get make run test tests check update review verify open close draft plan
		code work working session agent agents claude codex task tasks file files issue issues`) {
		stopwords[w] = true
	}
}

// Topics finds words that appear in the titles of two or more agents and returns,
// per agent ID, the topics it is about. The resumed-session marker counts as a topic.
func Topics(titles map[string]string) map[string][]string {
	words := map[string]map[string]bool{} // word -> agent IDs
	for id, title := range titles {
		if title == resumedTopic {
			add(words, resumedTopic, id)
			continue
		}
		for _, w := range tokens(title) {
			add(words, w, id)
		}
	}

	type count struct {
		word string
		n    int
	}
	var shared []count
	for w, ids := range words {
		if len(ids) >= 2 {
			shared = append(shared, count{w, len(ids)})
		}
	}
	sort.Slice(shared, func(i, j int) bool {
		if shared[i].n != shared[j].n {
			return shared[i].n > shared[j].n
		}
		return shared[i].word < shared[j].word
	})
	if len(shared) > maxTopics {
		shared = shared[:maxTopics]
	}

	out := map[string][]string{}
	for _, c := range shared {
		for id := range words[c.word] {
			out[id] = append(out[id], c.word)
		}
	}
	for id := range out {
		sort.Strings(out[id])
	}
	return out
}

func add(m map[string]map[string]bool, word, id string) {
	if m[word] == nil {
		m[word] = map[string]bool{}
	}
	m[word][id] = true
}

func tokens(title string) []string {
	fields := strings.FieldsFunc(strings.ToLower(title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	seen := map[string]bool{}
	var out []string
	for _, f := range fields {
		if len(f) < 3 || stopwords[f] || seen[f] || isNumber(f) {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}

func isNumber(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}
