package acquisition

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func respond(w http.ResponseWriter, value any, err error) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		var e serviceError
		if !errors.As(err, &e) {
			e = serviceError{503, "Acquisition unavailable"}
		}
		w.WriteHeader(e.status)
		value = map[string]string{"message": e.message}
	}
	_ = json.NewEncoder(w).Encode(value)
}
func decode(w http.ResponseWriter, r *http.Request, out any) error {
	limit := int64(16384)
	switch out.(type) {
	case *contract.DelugeScan:
		limit = 2 << 20
	case *contract.FormatSample:
		limit = 65536
	case *contract.MovieDispatch:
		// A verified box can add 500 episode fingerprints to a full rule.
		limit = 65536 + 500*67
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		return fail(400, "Invalid acquisition request")
	}
	return nil
}
func queryInt(r *http.Request, key string, fallback, minValue, maxValue int) (int, error) {
	v := r.URL.Query().Get(key)
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < minValue || n > maxValue {
		return 0, fail(400, "Invalid query parameter")
	}
	return n, nil
}
func (s *Service) Handler(token string) http.Handler {
	mux := http.NewServeMux()
	s.registerNative(mux, token)
	s.registerPreview(mux, token)
	s.registerFeed(mux, token)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		respond(w, map[string]string{"service": "acquisition", "status": "ok"}, nil)
	})
	register := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Cask-Admin") != "true" {
				respond(w, nil, fail(403, "Administrator access required"))
				return
			}
			if id := r.PathValue("id"); id != "" && !ident.ValidV7(id) {
				respond(w, nil, fail(400, "Invalid connection ID"))
				return
			}
			h(w, r)
		})))
	}
	register("POST /v1/collections/search", func(w http.ResponseWriter, r *http.Request) {
		var in contract.ShelfSearch
		if err := decode(w, r, &in); err != nil {
			respond(w, nil, err)
			return
		}
		out, err := s.searchShelf(r.Context(), token, in)
		respond(w, out, err)
	})
	register("POST /v1/categories/detect", func(w http.ResponseWriter, r *http.Request) {
		var in contract.CategoryProbe
		if err := decode(w, r, &in); err != nil {
			respond(w, nil, err)
			return
		}
		out, err := s.detectCategories(r.Context(), in)
		respond(w, out, err)
	})
	scoreFormat := func(w http.ResponseWriter, r *http.Request) {
		var in contract.FormatSample
		if err := decode(w, r, &in); err != nil {
			respond(w, nil, err)
			return
		}
		result, err := testFormat(in)
		respond(w, result, err)
	}
	register("POST /v1/format-test", scoreFormat)
	// Discovery recomputes the reviewed score before granting a monitor
	// permission to replace an existing file at the same resolution.
	mux.Handle("POST /v1/movie/score-baseline", auth.RequireService(token, http.HandlerFunc(scoreFormat)))
	register("GET /v1/adapters", func(w http.ResponseWriter, r *http.Request) { respond(w, s.Adapters(), nil) })
	register("GET /v1/connections", func(w http.ResponseWriter, r *http.Request) { respond(w, s.Connections(), nil) })
	register("GET /v1/connections/{id}", func(w http.ResponseWriter, r *http.Request) {
		c, ok := s.connection(r.PathValue("id"))
		if !ok {
			respond(w, nil, fail(404, "Connection not found"))
			return
		}
		respond(w, c.AcquisitionConnection, nil)
	})
	register("PUT /v1/connections/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in contract.AcquisitionConnectionWrite
		if err := decode(w, r, &in); err != nil {
			respond(w, nil, err)
			return
		}
		v, err := s.Put(r.PathValue("id"), in)
		respond(w, v, err)
	})
	register("DELETE /v1/connections/{id}", func(w http.ResponseWriter, r *http.Request) {
		revision, err := queryInt(r, "revision", 0, 1, 2147483647)
		if err != nil || revision == 0 {
			respond(w, nil, fail(400, "Required connection revision"))
			return
		}
		err = s.Delete(r.PathValue("id"), revision)
		respond(w, contract.AcquisitionAck{Accepted: err == nil}, err)
	})
	register("GET /v1/connections/{id}/probe", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Probe(r.Context(), r.PathValue("id"))
		respond(w, v, err)
	})
	register("GET /v1/releases", func(w http.ResponseWriter, r *http.Request) {
		limit, err := queryInt(r, "limit", 25, 1, 50)
		if err != nil {
			respond(w, nil, err)
			return
		}
		offset, err := queryInt(r, "offset", 0, 0, 5000)
		if err != nil {
			respond(w, nil, err)
			return
		}
		category, err := queryInt(r, "category", 0, 0, 9999999)
		if err != nil {
			respond(w, nil, err)
			return
		}
		v, err := s.Search(r.Context(), r.URL.Query().Get("query"), r.URL.Query().Get("source_id"), category, limit, offset)
		respond(w, v, err)
	})
	register("GET /v1/seeding-goals", func(w http.ResponseWriter, r *http.Request) {
		out := s.seedingSettings()
		if out.Goals == nil {
			out.Goals = []contract.SeedingGoal{}
		}
		respond(w, out, nil)
	})
	register("PUT /v1/seeding-goals", func(w http.ResponseWriter, r *http.Request) {
		var in contract.SeedingSettings
		if err := decode(w, r, &in); err != nil {
			respond(w, nil, err)
			return
		}
		out, err := s.saveSeeding(in)
		if out.Goals == nil {
			out.Goals = []contract.SeedingGoal{}
		}
		respond(w, out, err)
	})
	register("GET /v1/cross-seeds", func(w http.ResponseWriter, r *http.Request) { respond(w, s.crossOverview(), nil) })
	register("POST /v1/cross-seeds/search", func(w http.ResponseWriter, r *http.Request) {
		var in contract.CrossSeedSearch
		if err := decode(w, r, &in); err != nil {
			respond(w, nil, err)
			return
		}
		out, _, err := s.findSeeds(r.Context(), in, "")
		respond(w, out, err)
	})
	register("POST /v1/cross-seeds", func(w http.ResponseWriter, r *http.Request) {
		var in contract.CrossSeedCreate
		if err := decode(w, r, &in); err != nil {
			respond(w, nil, err)
			return
		}
		out, err := s.createSeed(r.Context(), in)
		respond(w, out, err)
	})
	register("GET /v1/transfers", func(w http.ResponseWriter, r *http.Request) {
		limit, err := queryInt(r, "limit", 0, 1, 100)
		if err != nil {
			respond(w, nil, err)
			return
		}
		offset, err := queryInt(r, "offset", 0, 0, 60000)
		if err != nil {
			respond(w, nil, err)
			return
		}
		q := r.URL.Query()
		v, err := s.queuePage(r.Context(), limit, offset, q.Get("query"), q.Get("observed_at"))
		respond(w, v, err)
	})
	return mux
}
