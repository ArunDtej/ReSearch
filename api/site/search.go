package site

import (
	"ReSearch/api/search"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"strconv"
	"strings"
)

var (
	maxHits = 10
)

type PageLink struct {
	IsEllipsis bool
	Page       int
}

func generatePagination(currentPage, totalPages int) []PageLink {
	if totalPages <= 1 {
		return nil
	}

	const pageWindow = 4
	var pages []PageLink

	// Always show first page
	pages = append(pages, PageLink{Page: 1})

	// Ellipsis after first page
	if currentPage > pageWindow+1 {
		pages = append(pages, PageLink{IsEllipsis: true})
	}

	// Window of pages around current page
	start := currentPage - pageWindow
	if start < 2 {
		start = 2
	}
	end := currentPage + pageWindow
	if end >= totalPages {
		end = totalPages - 1
	}

	for i := start; i <= end; i++ {
		pages = append(pages, PageLink{Page: i})
	}

	// Ellipsis before last page
	if currentPage < totalPages-pageWindow {
		pages = append(pages, PageLink{IsEllipsis: true})
	}

	// Always show last page
	if totalPages > 1 {
		pages = append(pages, PageLink{Page: totalPages})
	}

	// De-duplicate and clean up lone ellipsis
	var finalPages []PageLink
	for i, p := range pages {
		if i > 0 && p.Page == pages[i-1].Page {
			continue // skip duplicate
		}
		if i > 0 && p.IsEllipsis && pages[i-1].IsEllipsis {
			continue // skip duplicate ellipsis
		}
		if i > 0 && p.Page == pages[i-1].Page+1 && p.IsEllipsis {
			continue // skip ellipsis next to a number
		}
		if i > 0 && p.IsEllipsis && pages[i-1].Page == p.Page-1 {
			continue
		}
		finalPages = append(finalPages, p)
	}

	return finalPages
}

func SearchPage(w http.ResponseWriter, r *http.Request) {
	tmpl, err := template.ParseFiles("api/templates/search.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		tmpl.Execute(w, nil)
		return
	}

	page := 1
	if v := r.URL.Query().Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			http.Error(w, "invalid page number", http.StatusBadRequest)
			return
		}
		page = n
	}

	if page < 1 {
		page = 1
	}

	startOffset := (page - 1) * maxHits

	req := search.SearchRequest{
		Query: q,
	}
	req.StartOffset = &startOffset
	req.MaxHits = &maxHits

	body, code, err := search.QuickwitSearch(r.Context(), req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if code != 200 {
		http.Error(w, "failed to search", http.StatusInternalServerError)
		return
	}

	numHits, hits, tookMS := search.ParseQuickWitHits(body)
	tookSeconds := float64(tookMS) / 1000.0
	enrichedHits := search.EnrichHitsWithDetails(r.Context(), hits)

	totalPages := int(math.Ceil(float64(numHits) / float64(maxHits)))
	if page > totalPages {
		page = totalPages
	}

	prevPage := page - 1
	if prevPage < 1 {
		prevPage = 1
	}

	nextPage := page + 1
	if nextPage > totalPages {
		nextPage = totalPages
	}

	pages := generatePagination(page, totalPages)

	data := map[string]interface{}{
		"Query":      q,
		"NumHits":    numHits,
		"Hits":       enrichedHits,
		"Took":       fmt.Sprintf("%.2f", tookSeconds),
		"TotalPages": totalPages,
		"Page":       page,
		"PrevPage":   prevPage,
		"NextPage":   nextPage,
		"Pages":      pages,
	}

	tmpl.Execute(w, data)
}
