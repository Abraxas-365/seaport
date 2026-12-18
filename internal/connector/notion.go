package connector

import "strings"

// notionHint tells the agent where a Notion conversation is (a comment
// discussion on a page, "<page>/<discussion>") and how its reply reads
// there: a comment, inline formatting only.
func notionHint(chat, title string) string {
	page, discussion, ok := strings.Cut(chat, "/")
	if !ok || page == "" || discussion == "" {
		return ""
	}
	where := "page " + page
	if title != "" {
		where = "page \"" + title + "\" (" + page + ")"
	}
	return "Notion: a comment thread on " + where + ", discussion " + discussion +
		". Your reply is posted there as a comment. Comments show inline formatting only " +
		"(**bold**, *italic*, `code`, [text](url)): headings become bold lines, lists bullet or numbered lines, code blocks code, tables plain lines; there is no block structure, so keep it short. " +
		"Link with full URLs. Notion docks don't send files yet: put long output in a link instead.\n"
}
