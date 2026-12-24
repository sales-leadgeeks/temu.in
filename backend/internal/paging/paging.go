// Package paging gives every list endpoint the same page/limit parameters and
// the same pagination object.
package paging

import (
	"strconv"

	"github.com/gin-gonic/gin"
)

const (
	defaultLimit = 20
	MaxLimit     = 100
	maxPage      = 100_000
)

// Params reads page and limit. Missing or unusable values fall back to the
// defaults, and limit never exceeds MaxLimit.
func Params(c *gin.Context) (page, limit int) {
	page, err := strconv.Atoi(c.Query("page"))
	if err != nil || page < 1 || page > maxPage {
		page = 1
	}
	limit, err = strconv.Atoi(c.Query("limit"))
	if err != nil || limit < 1 {
		limit = defaultLimit
	}
	return page, min(limit, MaxLimit)
}

// Pagination accompanies every list.
type Pagination struct {
	Page  int   `json:"page"`
	Limit int   `json:"limit"`
	Total int64 `json:"total"`
}

func Meta(page, limit int, total int64) Pagination {
	return Pagination{Page: page, Limit: limit, Total: total}
}
