package domain

import "time"

// NewsItem is identified by (Source, ID). Version increases on edits and
// retractions. A retraction may lack a publication time or symbol bindings.
type NewsItem struct {
	ID, Version         int64
	Source, Title, Text string
	PublishedAt         time.Time
	Symbols             []string
	Deleted             bool
}
