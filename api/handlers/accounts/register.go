package accounts

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/catalog"
	"app/handlers/library"
	"app/handlers/support"
	"app/mega"
	"app/pool"
	"app/services"
)

const (
	recentLimit = 8
	labelLimit  = 80
)

var kindOrder = []string{"folder", "image", "video", "audio", "document", "archive", "code", "other"}

func Register(protected *routing.Router) {
	protected.Get("/accounts", Index)
	protected.Post("/accounts", Store)
	protected.Patch("/accounts/{id}", Update)
	protected.Delete("/accounts/{id}", Destroy)
	protected.Post("/accounts/{id}/relogin", Relogin)
	protected.Get("/overview", Overview)
}

type Summary struct {
	ID             string  `json:"id"`
	Email          string  `json:"email"`
	Label          string  `json:"label"`
	Status         string  `json:"status"`
	PlanName       *string `json:"planName,omitempty"`
	SpaceUsed      *uint64 `json:"spaceUsed,omitempty"`
	SpaceTotal     *uint64 `json:"spaceTotal,omitempty"`
	BandwidthUsed  *uint64 `json:"bandwidthUsed,omitempty"`
	BandwidthTotal *uint64 `json:"bandwidthTotal,omitempty"`
	Message        *string `json:"message,omitempty"`
}

func SummaryOf(info pool.Info) Summary {
	summary := Summary{ID: info.ID, Email: info.Email, Label: info.Label, Status: string(info.Status)}

	if info.Status == pool.StatusError {
		message := info.Message
		if message == "" {
			message = pool.ExpiredMessage
		}

		summary.Message = &message

		return summary
	}

	if info.Quota != nil {
		plan := info.Quota.Plan
		summary.PlanName = &plan
		summary.SpaceUsed = &info.Quota.SpaceUsed
		summary.SpaceTotal = &info.Quota.SpaceTotal
		summary.BandwidthUsed = &info.Quota.BandwidthUsed
		summary.BandwidthTotal = &info.Quota.BandwidthTotal
	}

	return summary
}

func summaries(infos []pool.Info) []Summary {
	result := make([]Summary, 0, len(infos))

	for _, info := range infos {
		result = append(result, SummaryOf(info))
	}

	return result
}

func Index(r *web.Request) *web.Response {
	infos, err := library.List(r, services.From(r).Pool)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"accounts": summaries(infos)})
}

type storeBody struct {
	Email            string `json:"email"`
	Password         string `json:"password"`
	Label            string `json:"label"`
	SecondFactorCode string `json:"secondFactorCode"`
}

func Store(r *web.Request) *web.Response {
	body, bad := support.Body[storeBody](r)
	if bad != nil {
		return bad
	}

	email := strings.TrimSpace(body.Email)
	if !strings.Contains(email, "@") || strings.ContainsAny(email, " \t") {
		return web.Abortf(http.StatusUnprocessableEntity, "Email MEGA tidak valid")
	}

	if body.Password == "" {
		return web.Abortf(http.StatusUnprocessableEntity, "Password MEGA wajib diisi")
	}

	if len([]rune(strings.TrimSpace(body.Label))) > labelLimit {
		return web.Abortf(http.StatusUnprocessableEntity, "Label terlalu panjang (maksimal 80 karakter)")
	}

	id, err := services.From(r).Pool.Add(r, email, body.Password, body.Label, strings.TrimSpace(body.SecondFactorCode))
	if err != nil {
		return loginFailure(err)
	}

	return web.JSON(map[string]string{"id": id})
}

type labelBody struct {
	Label string `json:"label"`
}

func Update(r *web.Request) *web.Response {
	body, bad := support.Body[labelBody](r)
	if bad != nil {
		return bad
	}

	label := strings.TrimSpace(body.Label)
	if label == "" {
		return web.Abortf(http.StatusUnprocessableEntity, "Label tidak boleh kosong")
	}

	if len([]rune(label)) > labelLimit {
		return web.Abortf(http.StatusUnprocessableEntity, "Label terlalu panjang (maksimal 80 karakter)")
	}

	if err := services.From(r).Pool.Rename(r, r.PathValue("id"), label); err != nil {
		return loginFailure(err)
	}

	return support.OK()
}

func Destroy(r *web.Request) *web.Response {
	accounts := services.From(r).Pool
	id := r.PathValue("id")

	if _, err := library.Label(r, id); err != nil {
		return loginFailure(err)
	}

	if err := accounts.Remove(r, id); err != nil {
		return web.Fail(err)
	}

	return support.OK()
}

type reloginBody struct {
	Password         string `json:"password"`
	SecondFactorCode string `json:"secondFactorCode"`
}

func Relogin(r *web.Request) *web.Response {
	body, bad := support.Body[reloginBody](r)
	if bad != nil {
		return bad
	}

	if body.Password == "" {
		return web.Abortf(http.StatusUnprocessableEntity, "Password MEGA wajib diisi")
	}

	if err := services.From(r).Pool.Relogin(r, r.PathValue("id"), body.Password, strings.TrimSpace(body.SecondFactorCode)); err != nil {
		return loginFailure(err)
	}

	return support.OK()
}

func loginFailure(err error) *web.Response {
	switch {
	case errors.Is(err, pool.ErrNotFound):
		return web.Abortf(http.StatusNotFound, "Akun tidak ditemukan")
	case errors.Is(err, pool.ErrExists):
		return web.Abortf(http.StatusConflict, "Akun MEGA ini sudah ditambahkan")
	case errors.Is(err, pool.ErrMismatch):
		return web.Abortf(http.StatusUnprocessableEntity, "Email dan password itu milik akun MEGA yang berbeda")
	case errors.Is(err, mega.EMFAREQUIRED):
		return web.Abortf(http.StatusUnprocessableEntity, "Kode verifikasi dua langkah diperlukan")
	case errors.Is(err, mega.ENOENT), errors.Is(err, mega.EKEY), errors.Is(err, mega.EARGS):
		return web.Abortf(http.StatusUnprocessableEntity, "Email atau password MEGA salah")
	case errors.Is(err, mega.EBLOCKED):
		return web.Abortf(http.StatusForbidden, "Akun MEGA ini diblokir")
	case errors.Is(err, mega.ERATELIMIT), errors.Is(err, mega.ETOOMANY):
		return web.Abortf(http.StatusTooManyRequests, "MEGA membatasi percobaan login, coba lagi nanti")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return web.Fail(err)
	}

	return web.Abortf(http.StatusBadGateway, "Gagal menghubungi MEGA")
}

type totals struct {
	Used         uint64 `json:"used"`
	Total        uint64 `json:"total"`
	Free         uint64 `json:"free"`
	AccountCount int    `json:"accountCount"`
	ReadyCount   int    `json:"readyCount"`
}

type kindStat struct {
	Kind  string `json:"kind"`
	Bytes int64  `json:"bytes"`
	Count int    `json:"count"`
}

func Overview(r *web.Request) *web.Response {
	snapshot, err := library.Load(r, services.From(r).Pool)
	if err != nil {
		return web.Fail(err)
	}

	sum := totals{AccountCount: len(snapshot.Infos)}

	for _, info := range snapshot.Infos {
		if info.Status != pool.StatusReady {
			continue
		}

		sum.ReadyCount++

		if info.Quota != nil {
			sum.Used += info.Quota.SpaceUsed
			sum.Total += info.Quota.SpaceTotal
		}
	}

	if sum.Total > sum.Used {
		sum.Free = sum.Total - sum.Used
	}

	stats := make(map[string]*kindStat, len(kindOrder))
	breakdown := make([]kindStat, len(kindOrder))

	for index, kind := range kindOrder {
		breakdown[index].Kind = kind
		stats[kind] = &breakdown[index]
	}

	files := []catalog.Item{}

	for _, account := range snapshot.Accounts {
		for _, entry := range account.Entries {
			if !library.IsNode(entry) || account.Zone(entry.Handle) != library.ZoneRoot {
				continue
			}

			item := account.Item(entry)
			stat := stats[item.Kind]
			stat.Count++

			if item.Size != nil {
				stat.Bytes += *item.Size
			}

			if !item.Directory {
				files = append(files, item)
			}
		}
	}

	library.SortByRecent(files)

	if len(files) > recentLimit {
		files = files[:recentLimit]
	}

	return web.JSON(map[string]any{
		"accounts":      summaries(snapshot.Infos),
		"totals":        sum,
		"kindBreakdown": breakdown,
		"recent":        files,
	})
}
