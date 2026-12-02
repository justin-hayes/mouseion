package domain

type MyBooksBrowseResult struct {
	// Items is the page: every Book is one ordinary row.
	Items      []MyBook
	ScopeTotal int
	// Total counts every matching Book; paging uses it as the row count.
	Total    int
	AllCount int
}
