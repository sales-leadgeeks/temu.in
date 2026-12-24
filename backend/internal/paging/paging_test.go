package paging

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestParams(t *testing.T) {
	for query, want := range map[string][2]int{
		"": {1, 20}, "?page=3&limit=50": {3, 50}, "?page=0&limit=0": {1, 20}, "?page=-1&limit=-5": {1, 20},
		"?page=x&limit=y": {1, 20}, "?limit=100000": {1, 100}, "?page=99999999999": {1, 20},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/"+query, nil)
		if page, limit := Params(c); page != want[0] || limit != want[1] {
			t.Errorf("%q = %d, %d, want %v", query, page, limit, want)
		}
	}
}
