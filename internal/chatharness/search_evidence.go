package chatharness

import (
	"strings"
	"unicode/utf8"
)

// Keep at least one distinct source from each query before filling the rest
// of the prompt. A long first result must not hide the second language.
func MergeSearchEvidence(results ...string) string {
	var groups [][]string
	for _, result := range results {
		var source, query, title, link, published, snippet string
		var group []string
		flush := func() {
			if strings.HasPrefix(link, "https://") || strings.HasPrefix(link, "http://") {
				var b strings.Builder
				if source != "" {
					b.WriteString("Source ID: " + source + "\n")
				}
				if query != "" {
					b.WriteString("Query: " + compactText(query, 120) + "\n")
				}
				b.WriteString("Title: " + compactText(title, 120) + "\nLink: " + link + "\n")
				if published != "" {
					b.WriteString("Published: " + compactText(published, 60) + "\n")
				}
				if snippet != "" {
					b.WriteString("Snippet: " + compactText(snippet, 230) + "\n")
				}
				group = append(group, b.String())
			}
			title, link, published, snippet = "", "", "", ""
		}
		for _, line := range strings.Split(result, "\n") {
			key, val, ok := strings.Cut(strings.TrimSpace(line), ": ")
			if !ok {
				continue
			}
			switch key {
			case "Source ID":
				source = val
			case "Query":
				flush()
				if len(group) > 0 {
					groups = append(groups, group)
					group = nil
				}
				query = val
			case "Title":
				flush()
				title = val
			case "Link", "URL":
				link = val
			case "Published", "Published At":
				published = val
			case "Snippet":
				snippet = val
			}
		}
		flush()
		if len(group) > 0 {
			groups = append(groups, group)
		}
	}
	var b strings.Builder
	b.WriteString("Multilingual search evidence. Prefer direct sources, reconcile conflicting dates and facts, cite only supporting links. Answer in the user's requested language.\n")
	remaining := 2350 - utf8.RuneCountInString(b.String())
	seen := map[string]bool{}
	for len(seen) < 6 {
		added := false
		for i, group := range groups {
			for len(group) > 0 {
				entry := group[0]
				group = group[1:]
				groups[i] = group
				src := ExtractWebEvidenceSources(entry, 1)
				if len(src) == 0 || seen[src[0].URL] {
					continue
				}
				size := utf8.RuneCountInString(entry)
				if size > remaining {
					continue
				}
				b.WriteString(entry)
				remaining -= size
				seen[src[0].URL] = true
				added = true
				break
			}
			if len(seen) >= 6 {
				break
			}
		}
		if !added {
			break
		}
	}
	if len(seen) == 0 {
		return ""
	}
	return b.String()
}
