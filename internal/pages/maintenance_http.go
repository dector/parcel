package pages

import (
	"database/sql"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/a-h/templ"

	"parcel/internal/ids"
	"parcel/internal/store"
)

const (
	maintenancePath     = "/admin/maintenance"
	cleanupScanPath     = maintenancePath + "/scan"
	cleanupProcessPath  = maintenancePath + "/process"
	cleanupPlanLifetime = 15 * time.Minute
	maxCleanupPlans     = 32
)

type cleanupPlan struct {
	Token     string
	ExpiresAt time.Time
	Items     []cleanupItem
	RootInfo  fs.FileInfo
}

type maintenance struct {
	db    *sql.DB
	mu    sync.Mutex
	plans map[string]cleanupPlan // Latest scan per browser session.
}

func registerMaintenanceRoutes(mux *http.ServeMux, db *sql.DB) {
	m := &maintenance{db: db, plans: make(map[string]cleanupPlan)}
	protect := http.NewCrossOriginProtection().Handler
	mux.Handle("GET "+maintenancePath, templ.Handler(maintenancePage()))
	mux.Handle("POST "+cleanupScanPath, protect(http.HandlerFunc(m.scan)))
	mux.Handle("POST "+cleanupProcessPath, protect(http.HandlerFunc(m.process)))
}

func (m *maintenance) scan(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := r.ParseForm(); err != nil || r.PostForm.Get("lost-files") != "on" {
		http.Error(w, "Select Lost files to scan.", http.StatusBadRequest)
		return
	}
	plan, err := scanLostFiles(r.Context(), m.db)
	if err != nil {
		log.Printf("scan upload storage: %v", err)
		http.Error(w, "Couldn’t scan upload storage. Check that the upload directory is available, then try again. No changes were made.", http.StatusInternalServerError)
		return
	}
	if len(plan.Items) > 0 {
		plan.Token, err = ids.NewUploadUID()
		if err != nil {
			log.Printf("generate cleanup token: %v", err)
			http.Error(w, "Couldn’t prepare this scan. Try again.", http.StatusInternalServerError)
			return
		}
	}
	m.savePlan(r.Context().Value(sessionKey{}).(store.SessionIdentity).UID, &plan)
	templ.Handler(cleanupPreview(plan)).ServeHTTP(w, r)
}

func (m *maintenance) savePlan(sessionUID string, plan *cleanupPlan) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()
	delete(m.plans, sessionUID)
	if plan.Token == "" {
		return
	}
	var oldest string
	for uid, saved := range m.plans {
		if !now.Before(saved.ExpiresAt) {
			delete(m.plans, uid)
		} else if oldest == "" || saved.ExpiresAt.Before(m.plans[oldest].ExpiresAt) {
			oldest = uid
		}
	}
	if len(m.plans) >= maxCleanupPlans {
		delete(m.plans, oldest)
	}
	plan.ExpiresAt = now.Add(cleanupPlanLifetime)
	m.plans[sessionUID] = *plan
}

func (m *maintenance) takeSelection(sessionUID, token string, indexes []string) (cleanupPlan, int) {
	m.mu.Lock()
	defer m.mu.Unlock()

	plan, ok := m.plans[sessionUID]
	if !ok || token != plan.Token || !time.Now().Before(plan.ExpiresAt) {
		return cleanupPlan{}, http.StatusConflict
	}
	selected := make([]bool, len(plan.Items))
	for _, index := range indexes {
		i, err := strconv.Atoi(index)
		if err != nil || i < 0 || i >= len(selected) {
			return cleanupPlan{}, http.StatusBadRequest
		}
		selected[i] = true
	}
	var items []cleanupItem
	for i, item := range plan.Items {
		if selected[i] {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		return cleanupPlan{}, http.StatusBadRequest
	}
	delete(m.plans, sessionUID)
	plan.Items = items
	return plan, http.StatusOK
}

func (m *maintenance) process(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Couldn’t read this selection.", http.StatusBadRequest)
		return
	}
	plan, status := m.takeSelection(r.Context().Value(sessionKey{}).(store.SessionIdentity).UID, r.PostForm.Get("plan"), r.PostForm["item"])
	if status != http.StatusOK {
		if status == http.StatusConflict {
			http.Error(w, "This preview is no longer available. Go back and scan again.", status)
		} else {
			http.Error(w, "Select valid items from the preview.", status)
		}
		return
	}
	result, err := processLostFiles(r.Context(), m.db, plan)
	if err != nil {
		log.Printf("prepare upload cleanup: %v", err)
		http.Error(w, "Couldn’t start cleanup. No changes were made. Go back and scan again.", http.StatusInternalServerError)
		return
	}
	templ.Handler(cleanupReport(result)).ServeHTTP(w, r)
}
