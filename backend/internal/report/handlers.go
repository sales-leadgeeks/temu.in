package report

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/paging"
)

type Handlers struct {
	service   *Service
	providers auth.ProviderLookup
}

func NewHandlers(service *Service, providers auth.ProviderLookup) *Handlers {
	return &Handlers{service: service, providers: providers}
}

func (h *Handlers) Register(private, admin *gin.RouterGroup) {
	private.GET("/providers/:providerId/analytics", h.Analytics)
	private.GET("/providers/:providerId/customers", h.Customers)
	private.GET("/providers/:providerId/export/bookings", h.ExportBookings)
	private.GET("/providers/:providerId/export/earnings", h.ExportEarnings)
	admin.GET("/overview", h.Overview)
}

const maxRangeDays = 366

// queryRange reads from and to, by default the last 30 days in the time zone.
func queryRange(c *gin.Context, now time.Time, zone string) (Range, bool) {
	r := Range{To: localtime.Date(now, zone)}
	r.From = r.To.AddDate(0, 0, -29)
	for name, into := range map[string]*time.Time{"from": &r.From, "to": &r.To} {
		raw := c.Query(name)
		if raw == "" {
			continue
		}
		v, err := time.Parse(localtime.DateLayout, raw)
		if err != nil {
			apierr.Respond(c, apierr.Invalid(name+" must be YYYY-MM-DD"))
			return r, false
		}
		*into = v
	}
	if r.To.Before(r.From) || r.To.Sub(r.From) >= maxRangeDays*24*time.Hour {
		apierr.Respond(c, apierr.Invalid("the range must cover 1 to 366 days"))
		return r, false
	}
	return r, true
}

func (h *Handlers) provider(c *gin.Context) (*models.ServiceProvider, bool) {
	id := c.Param("providerId")
	if !auth.RequireProviderAccess(c, id, h.providers) {
		return nil, false
	}
	p, err := h.providers.GetProvider(id)
	if err != nil {
		apierr.Respond(c, err)
		return nil, false
	}
	return p, true
}

func (h *Handlers) Analytics(c *gin.Context) {
	p, ok := h.provider(c)
	if !ok {
		return
	}
	r, ok := queryRange(c, h.service.now(), p.Timezone)
	if !ok {
		return
	}
	out, err := h.service.Provider(c.Request.Context(), p.ID, r)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"from": r.From.Format(localtime.DateLayout), "to": r.To.Format(localtime.DateLayout), "analytics": out})
}

func (h *Handlers) Customers(c *gin.Context) {
	p, ok := h.provider(c)
	if !ok {
		return
	}
	page, limit := paging.Params(c)
	out, total, err := h.service.Customers(c.Request.Context(), p.ID, c.Query("q"), page, limit)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"customers": out, "pagination": paging.Meta(page, limit, total)})
}

// export sends a CSV file. Once streaming has begun the status cannot change,
// so a failure is written into the file, where the reader will see it.
func export(c *gin.Context, name string, r Range, write func(w io.Writer, flush func()) error) {
	// Large exports may take longer than ordinary answers.
	_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(10 * time.Minute))
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s-%s.csv"`, name, r.From.Format("20060102"), r.To.Format("20060102")))
	if err := write(c.Writer, c.Writer.Flush); err != nil {
		if !c.Writer.Written() {
			c.Writer.Header().Del("Content-Disposition")
			apierr.Respond(c, err)
			return
		}
		slog.ErrorContext(c.Request.Context(), "export stopped halfway", "export", name, "error", err)
		_, _ = io.WriteString(c.Writer, "\r\n# ERROR: this export is incomplete, please try again\r\n")
	}
}

func exportLocale(c *gin.Context) string {
	if c.Query("locale") == "en" {
		return "en"
	}
	return "id"
}

func (h *Handlers) ExportBookings(c *gin.Context) {
	p, ok := h.provider(c)
	if !ok {
		return
	}
	r, ok := queryRange(c, h.service.now(), p.Timezone)
	if !ok {
		return
	}
	status := c.Query("status")
	if status != "" && !slices.Contains(models.BookingStatuses, status) {
		apierr.Respond(c, apierr.Invalid("unknown booking status"))
		return
	}
	export(c, "bookings", r, func(w io.Writer, flush func()) error {
		return h.service.ExportBookings(c.Request.Context(), w, flush, p, r, status, exportLocale(c))
	})
}

func (h *Handlers) ExportEarnings(c *gin.Context) {
	p, ok := h.provider(c)
	if !ok {
		return
	}
	r, ok := queryRange(c, h.service.now(), p.Timezone)
	if !ok {
		return
	}
	export(c, "earnings", r, func(w io.Writer, flush func()) error {
		return h.service.ExportEarnings(c.Request.Context(), w, flush, p, r, exportLocale(c))
	})
}

func (h *Handlers) Overview(c *gin.Context) {
	r, ok := queryRange(c, h.service.now(), localtime.Jakarta)
	if !ok {
		return
	}
	out, err := h.service.Overview(c.Request.Context(), r)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"from": r.From.Format(localtime.DateLayout), "to": r.To.Format(localtime.DateLayout), "overview": out})
}
