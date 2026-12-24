package report

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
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
	// exports bounds how many are written at once.
	exports chan struct{}
}

var ErrBusy = apierr.New(http.StatusServiceUnavailable, "busy", "too many files are being processed, please try again in a moment")

func NewHandlers(service *Service, providers auth.ProviderLookup) *Handlers {
	return &Handlers{service: service, providers: providers, exports: make(chan struct{}, 3)}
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

// export sends a CSV file. It is written to disk first: the database connection
// is free again before a slow client downloads the first byte, and a failure is
// an error instead of half a file.
func (h *Handlers) export(c *gin.Context, name string, r Range, write func(w io.Writer) error) {
	select {
	case h.exports <- struct{}{}:
	default:
		apierr.Respond(c, ErrBusy)
		return
	}
	file, size, err := spool(write)
	<-h.exports
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	defer os.Remove(file.Name())
	defer file.Close()
	_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(10 * time.Minute))
	c.DataFromReader(http.StatusOK, size, "text/csv; charset=utf-8", file, map[string]string{
		"Content-Disposition": fmt.Sprintf(`attachment; filename="%s-%s-%s.csv"`, name, r.From.Format("20060102"), r.To.Format("20060102")),
	})
}

func spool(write func(w io.Writer) error) (*os.File, int64, error) {
	file, err := os.CreateTemp("", "export-*.csv")
	if err != nil {
		return nil, 0, fmt.Errorf("create export file: %w", err)
	}
	buffered := bufio.NewWriterSize(file, 64<<10)
	err = errors.Join(write(buffered), buffered.Flush())
	size, sizeErr := file.Seek(0, io.SeekCurrent)
	_, rewindErr := file.Seek(0, io.SeekStart)
	if err = errors.Join(err, sizeErr, rewindErr); err != nil {
		file.Close()
		os.Remove(file.Name())
		return nil, 0, err
	}
	return file, size, nil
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
	h.export(c, "bookings", r, func(w io.Writer) error {
		return h.service.ExportBookings(c.Request.Context(), w, p, r, status, exportLocale(c))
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
	h.export(c, "earnings", r, func(w io.Writer) error {
		return h.service.ExportEarnings(c.Request.Context(), w, p, r, exportLocale(c))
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
