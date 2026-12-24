package fakemidtrans

import (
	"html/template"
	"net/http"
)

var pageTemplate = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="id"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Simulasi Midtrans</title>
<style>body{font:16px system-ui;max-width:26rem;margin:2rem auto;padding:0 1rem;color:#1c1917}
button,select{font:inherit;width:100%;padding:.75rem;margin:.25rem 0;border:1px solid #a8a29e;border-radius:.5rem;background:#fff}
.note{background:#fef3c7;padding:.75rem;border-radius:.5rem}</style></head><body>
<p class="note">Simulasi pembayaran untuk pengembangan. Tidak ada uang yang berpindah.</p>
<h1>Rp {{.Amount}}</h1><p>{{.Description}}</p><p>Order <code>{{.OrderID}}</code></p>
<p>Status: <strong data-testid="status">{{if .Status}}{{.Status}}{{else}}belum memilih metode{{end}}</strong></p>
{{if .Open}}<form method="post">
<label>Metode pembayaran <select name="payment_type"><option value="qris">QRIS</option><option value="gopay">GoPay</option>
<option value="credit_card">Kartu kredit</option><option value="bank_transfer">Transfer bank (tanpa refund API)</option></select></label>
<button name="status" value="settlement">Bayar</button><button name="status" value="pending">Bayar nanti</button>
<button name="status" value="deny">Tolak pembayaran</button><button name="status" value="expire">Kedaluwarsakan</button></form>{{end}}
{{if .FinishURL}}<p><a href="{{.FinishURL}}">Kembali ke Temu.in</a></p>{{end}}
</body></html>`))

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	tx := s.lookupToken(r.PathValue("token"))
	if tx == nil {
		http.Error(w, "token not found", http.StatusNotFound)
		return
	}
	open := s.cfg.Now().Before(tx.ExpiresAt) && (tx.Status == "" || tx.Status == "pending" || tx.Status == "deny")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pageTemplate.Execute(w, struct {
		*Transaction
		Open bool
	}{tx, open})
}
