package rss

import (
	"strings"
	"time"
)

// Shared conversion constants.
const (
	jsonFeedVersion11 = "https://jsonfeed.org/version/1.1"
	atomTypeText      = "text"
	atomTypeHTML      = "html"
)

// ToJSONFeed converts an RSS feed to a JSON Feed document.
func (r *RSS) ToJSONFeed() *JSONFeed {
	jf := &JSONFeed{
		Version:     jsonFeedVersion11,
		Title:       r.Channel.Title,
		Description: r.Channel.Description,
		HomePageURL: r.Channel.Link,
	}

	if r.Channel.Image != nil {
		jf.Icon = r.Channel.Image.URL
	}

	for _, item := range r.Channel.Items {
		id := item.Link
		if item.GUID != nil && item.GUID.Value != "" {
			id = item.GUID.Value
		}
		ji := JSONFeedItem{
			ID:          id,
			URL:         item.Link,
			Title:       item.Title,
			Summary:     item.Description,
			ExternalURL: item.Comments,
		}

		// Content: prefer content:encoded, fall back to description.
		if item.Content != "" {
			ji.ContentHTML = item.Content
		} else {
			ji.ContentHTML = item.Description
		}

		if item.Author != "" {
			ji.Authors = []JSONFeedAuthor{{Name: item.Author}}
		}

		if item.PubDate != "" {
			ji.DatePublished = rfc822ToRFC3339(item.PubDate)
		}

		if item.Enclosure != nil {
			ji.Attachments = []JSONFeedAttachment{{
				URL:         item.Enclosure.URL,
				MimeType:    item.Enclosure.Type,
				SizeInBytes: item.Enclosure.Length,
			}}
		}

		for _, cat := range item.Category {
			ji.Tags = append(ji.Tags, cat.Value)
		}

		jf.Items = append(jf.Items, ji)
	}

	return jf
}

// setAtomContent accepts only inline text or markup. External content is
// never fetched, and binary MIME payloads are not displayable character data.
func (item *JSONFeedItem) setAtomContent(t AtomText) bool {
	if t.Src != "" || strings.TrimSpace(t.Body) == "" {
		return false
	}
	kind := t.mediaType()
	switch {
	case kind == atomTypeHTML, kind == "text/html", isXHTML(kind):
		item.ContentHTML = t.Body
	case kind == "", kind == atomTypeText, strings.HasPrefix(kind, "text/"):
		item.ContentText = t.Body
	default:
		return false
	}
	return true
}

// ToJSONFeed converts an Atom feed to a JSON Feed document.
// When there is no usable inline content, prefer the typed summary,
// then the entry title as plain text. A missing title leaves content empty.
func (f *Feed) ToJSONFeed() *JSONFeed {
	jf := &JSONFeed{
		Version: jsonFeedVersion11,
		Title:   f.Title,
	}

	for _, l := range f.Links {
		switch l.Rel {
		case relAlternate, "":
			jf.HomePageURL = l.Href
		case "self":
			jf.FeedURL = l.Href
		case "hub":
			jf.Hubs = append(jf.Hubs, JSONFeedHub{Type: "WebSub", URL: l.Href})
		}
	}

	for _, entry := range f.Entries {
		summary := entry.Summary.forJSONFeed()
		ji := JSONFeedItem{
			ID:      entry.ID,
			Title:   entry.Title,
			Summary: summary.Body,
		}

		if !ji.setAtomContent(entry.Content.forJSONFeed()) && !ji.setAtomContent(summary) {
			ji.ContentText = entry.Title
		}

		if entry.Published != "" {
			ji.DatePublished = entry.Published
		}
		if entry.Updated != "" {
			ji.DateModified = entry.Updated
		}

		for _, a := range entry.Authors {
			if a.Name != "" || a.URI != "" {
				ji.Authors = append(ji.Authors, JSONFeedAuthor{Name: a.Name, URL: a.URI})
			}
		}

		for _, l := range entry.Links {
			switch l.Rel {
			case relAlternate, "":
				if ji.URL == "" {
					ji.URL = l.Href
				}
			case relRelated:
				ji.ExternalURL = l.Href
			case relEnclosure:
				ji.Attachments = append(ji.Attachments, JSONFeedAttachment{
					URL:      l.Href,
					MimeType: l.Type,
				})
			}
		}

		for _, cat := range entry.Categories {
			ji.Tags = append(ji.Tags, cat.Term)
		}

		jf.Items = append(jf.Items, ji)
	}

	return jf
}

// ToRSS converts a JSON Feed to an RSS feed.
func (jf *JSONFeed) ToRSS() *RSS {
	rss := &RSS{
		Channel: Channel{
			Title:       jf.Title,
			Description: jf.Description,
			Link:        jf.HomePageURL,
			Language:    jf.Language,
		},
	}
	if len(jf.Authors) > 0 {
		rss.Channel.ManagingEditor = jf.Authors[0].Name
	}
	if jf.Icon != "" {
		rss.Channel.Image = &Image{URL: jf.Icon, Title: jf.Title, Link: jf.HomePageURL}
	}

	for _, item := range jf.Items {
		guid := &GUID{Value: item.ID, IsPermaLink: false}
		if item.URL != "" && item.ID == item.URL {
			guid.IsPermaLink = true
		}
		ri := Item{
			Title:  item.Title,
			Link:   item.URL,
			GUID:   guid,
			Author: jsonFeedAuthorName(item.Authors),
		}

		// Content: prefer content_html, fall back to content_text.
		if item.ContentHTML != "" {
			ri.Content = item.ContentHTML
		}
		if item.ContentHTML == "" && item.ContentText != "" {
			ri.Description = item.ContentText
		} else if item.Summary != "" {
			ri.Description = item.Summary
		}

		if item.DatePublished != "" {
			ri.PubDate = rfc3339ToRFC822(item.DatePublished)
		}

		if len(item.Attachments) > 0 {
			ri.Enclosure = &Enclosure{
				URL:    item.Attachments[0].URL,
				Type:   item.Attachments[0].MimeType,
				Length: item.Attachments[0].SizeInBytes,
			}
		}

		for _, tag := range item.Tags {
			ri.Category = append(ri.Category, Category{Value: tag})
		}

		rss.Channel.Items = append(rss.Channel.Items, ri)
	}

	return rss
}

// ToAtom converts a JSON Feed to an Atom feed.
func (jf *JSONFeed) ToAtom() *Feed {
	feed := &Feed{
		ID:       jf.FeedURL,
		Title:    jf.Title,
		Subtitle: jf.Description,
		Icon:     jf.Icon,
		Logo:     jf.Favicon,
		Updated:  jfTitleFallbackTime(jf),
		Rights:   "",
	}
	if feed.ID == "" {
		feed.ID = jf.HomePageURL // a stable feed identifier is required
	}
	if len(jf.Authors) > 0 {
		feed.Authors = []Author{{Name: jf.Authors[0].Name, URI: jf.Authors[0].URL}}
	}

	if jf.HomePageURL != "" {
		feed.Links = append(feed.Links, Link{Href: jf.HomePageURL, Rel: relAlternate})
	}
	if jf.FeedURL != "" {
		feed.Links = append(feed.Links, Link{Href: jf.FeedURL, Rel: "self"})
	}
	for _, hub := range jf.Hubs {
		feed.Links = append(feed.Links, Link{Href: hub.URL, Rel: "hub"})
	}

	for _, item := range jf.Items {
		entry := Entry{
			Title:     item.Title,
			ID:        item.ID,
			Summary:   AtomText{Type: atomTypeText, Body: item.Summary},
			Content:   AtomText{Type: atomTypeHTML, Body: item.ContentHTML},
			Published: item.DatePublished,
			Updated:   item.DateModified,
		}
		if entry.Updated == "" {
			entry.Updated = item.DatePublished // updated is required by RFC 4287
		}

		if entry.Content.Body == "" && item.ContentText != "" {
			entry.Content = AtomText{Type: atomTypeText, Body: item.ContentText}
		}

		for _, a := range item.Authors {
			entry.Authors = append(entry.Authors, Author{Name: a.Name, URI: a.URL})
		}

		if item.URL != "" {
			entry.Links = append(entry.Links, Link{Href: item.URL, Rel: relAlternate})
		}
		if item.ExternalURL != "" {
			entry.Links = append(entry.Links, Link{Href: item.ExternalURL, Rel: relRelated})
		}
		for _, att := range item.Attachments {
			entry.Links = append(entry.Links, Link{
				Href: att.URL,
				Rel:  relEnclosure,
				Type: att.MimeType,
			})
		}

		for _, tag := range item.Tags {
			entry.Categories = append(entry.Categories, AtomCategory{Term: tag})
		}

		feed.Entries = append(feed.Entries, entry)
	}

	return feed
}

// jfTitleFallbackTime finds a timestamp for the required Atom updated
// element: the newest date_modified, else date_published across items.
func jfTitleFallbackTime(jf *JSONFeed) string {
	for _, item := range jf.Items {
		if item.DateModified != "" {
			return item.DateModified
		}
	}
	for _, item := range jf.Items {
		if item.DatePublished != "" {
			return item.DatePublished
		}
	}
	return ""
}

// jsonFeedAuthorName returns the first author's name, or empty string.
func jsonFeedAuthorName(authors []JSONFeedAuthor) string {
	if len(authors) > 0 {
		return authors[0].Name
	}
	return ""
}

// rfc822Layouts covers the date shapes real-world feeds emit. The RSS 2.0
// spec mandates RFC 822 (2-digit year, optional seconds), but four-digit-year
// RFC 1123 forms are ubiquitous, some feeds drop the day-of-week, and older
// generators append a parenthesized timezone comment ("+0800 (CST)").
var rfc822Layouts = []string{
	time.RFC1123Z, // Mon, 02 Jan 2006 15:04:05 -0700
	time.RFC1123,  // Mon, 02 Jan 2006 15:04:05 MST
	time.RFC822Z,  // 02 Jan 06 15:04 -0700
	time.RFC822,   // 02 Jan 06 15:04 MST
	"Mon, 02 Jan 2006 15:04 -0700",
	"Mon, 02 Jan 2006 15:04 MST",
	"Mon, 02 Jan 06 15:04:05 -0700",
	"Mon, 02 Jan 06 15:04:05 MST",
	"Mon, 02 Jan 2006 15:04:05 UT",
	"Mon, 02 Jan 2006 15:04:05 Z",
	"Mon, 2 Jan 2006 15:04:05 -0700",
	"Mon, 2 Jan 2006 15:04:05 MST",
}

// rfc822ToRFC3339 converts an RFC 822 date string to RFC 3339 format.
// Falls back to the input as-is when no known layout matches.
func rfc822ToRFC3339(s string) string {
	s = strings.TrimSpace(s)
	// Strip a trailing parenthesized timezone comment: "+0800 (CST)" -> "+0800".
	if i := strings.IndexByte(s, '('); i > 0 {
		s = strings.TrimSpace(s[:i])
	}
	for _, layout := range rfc822Layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format(time.RFC3339)
		}
	}
	return s
}

// rfc3339ToRFC822 converts an RFC 3339 date string to RFC 822 format.
// Fractional seconds (allowed by JSON Feed) are accepted and dropped.
func rfc3339ToRFC822(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s // Return as-is if parsing fails.
	}
	return t.Format(time.RFC1123Z)
}
