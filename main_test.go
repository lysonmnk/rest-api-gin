package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/lysonmnk/rest-api-gin/middleware"
	"github.com/lysonmnk/rest-api-gin/models"
	"github.com/lysonmnk/rest-api-gin/repository"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type memUserRepo struct {
	mu     sync.Mutex
	users  []models.User
	nextID uint
}

func (m *memUserRepo) FindByUsername(username string) (*models.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if u.Username == username {
			copyU := u
			return &copyU, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (m *memUserRepo) Create(user *models.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if u.Username == user.Username {
			return gorm.ErrDuplicatedKey
		}
	}
	user.ID = m.nextID
	m.nextID++
	m.users = append(m.users, *user)
	return nil
}

func (m *memUserRepo) Update(user *models.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.users {
		if m.users[i].ID == user.ID {
			m.users[i] = *user
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}

type memLoanRepo struct {
	mu     sync.Mutex
	loans  []models.Loan
	nextID uint
	users  *memUserRepo
	books  *memBookRepo
}

func (m *memLoanRepo) FindAll() ([]models.Loan, error) {
	loans, _, err := m.FindFiltered(nil, models.LoanFilter{})
	return loans, err
}

func (m *memLoanRepo) FindByUserID(userID uint) ([]models.Loan, error) {
	loans, _, err := m.FindFiltered(&userID, models.LoanFilter{})
	return loans, err
}

func (m *memLoanRepo) FindFiltered(userID *uint, filter models.LoanFilter) ([]models.Loan, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	st := strings.ToLower(strings.TrimSpace(filter.Status))
	out := make([]models.Loan, 0)
	for i := len(m.loans) - 1; i >= 0; i-- {
		l := m.loans[i]
		l.ComputeDerived(now)
		if userID != nil && l.UserID != *userID {
			continue
		}
		if st == models.LoanStatusBorrowed && l.Status != models.LoanStatusBorrowed {
			continue
		}
		if st == models.LoanStatusReturned && l.Status != models.LoanStatusReturned {
			continue
		}
		if st == "overdue" && !l.IsOverdue {
			continue
		}
		out = append(out, l)
	}
	total := int64(len(out))
	if filter.Limit > 0 {
		page := filter.Page
		if page < 1 {
			page = 1
		}
		start := (page - 1) * filter.Limit
		if start >= len(out) {
			return []models.Loan{}, total, nil
		}
		end := start + filter.Limit
		if end > len(out) {
			end = len(out)
		}
		out = out[start:end]
	}
	return out, total, nil
}

func (m *memLoanRepo) FindByID(id uint) (*models.Loan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for _, l := range m.loans {
		if l.ID == id {
			copyL := l
			copyL.ComputeDerived(now)
			return &copyL, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (m *memLoanRepo) Create(loan *models.Loan) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	loan.ID = m.nextID
	m.nextID++
	m.loans = append(m.loans, *loan)
	return nil
}

func (m *memLoanRepo) Update(loan *models.Loan) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.loans {
		if m.loans[i].ID == loan.ID {
			m.loans[i] = *loan
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}

func (m *memLoanRepo) HasActiveLoanForBook(bookID uint) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, l := range m.loans {
		if l.BookID == bookID && l.Status == models.LoanStatusBorrowed {
			return true, nil
		}
	}
	return false, nil
}

func (m *memLoanRepo) HasAnyLoanForBook(bookID uint) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, l := range m.loans {
		if l.BookID == bookID {
			return true, nil
		}
	}
	return false, nil
}

func (m *memLoanRepo) BorrowAtomic(userID uint, username, borrower string, bookID uint, days, maxActive int) (*models.Loan, error) {
	if m.users != nil {
		m.users.mu.Lock()
		defer m.users.mu.Unlock()
		foundUser := false
		for _, u := range m.users.users {
			if u.ID == userID {
				foundUser = true
				break
			}
		}
		if !foundUser {
			return nil, repository.ErrUserNotFound
		}
	}
	m.books.mu.Lock()
	defer m.books.mu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()

	activeCount := 0
	for _, l := range m.loans {
		if l.UserID == userID && l.Status == models.LoanStatusBorrowed {
			if l.BookID == bookID {
				return nil, repository.ErrAlreadyBorrowed
			}
			activeCount++
		}
	}
	if maxActive > 0 && activeCount >= maxActive {
		return nil, repository.ErrBorrowLimitReached
	}

	idx := -1
	for i := range m.books.books {
		if m.books.books[i].ID == bookID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, repository.ErrBookNotFound
	}
	if m.books.books[idx].Stock <= 0 {
		return nil, repository.ErrBookOutOfStock
	}
	m.books.books[idx].Stock--

	now := time.Now()
	created := models.Loan{
		ID:         m.nextID,
		BookID:     m.books.books[idx].ID,
		BookTitle:  m.books.books[idx].Title,
		BookAuthor: m.books.books[idx].Author,
		UserID:     userID,
		Username:   username,
		Borrower:   borrower,
		Status:     models.LoanStatusBorrowed,
		BorrowedAt: now,
		DueAt:      now.AddDate(0, 0, days),
	}
	m.nextID++
	created.ComputeDerived(now)
	m.loans = append(m.loans, created)
	return &created, nil
}

func (m *memLoanRepo) ReturnAtomic(loanID, actorUserID uint, isAdmin bool) (*models.Loan, error) {
	m.mu.Lock()
	var targetBookID, targetUserID uint
	found := false
	for _, l := range m.loans {
		if l.ID == loanID {
			targetBookID = l.BookID
			targetUserID = l.UserID
			found = true
			break
		}
	}
	m.mu.Unlock()
	if !found {
		return nil, repository.ErrLoanNotFound
	}

	if m.users != nil {
		m.users.mu.Lock()
		defer m.users.mu.Unlock()
		hasUser := false
		for _, u := range m.users.users {
			if u.ID == targetUserID {
				hasUser = true
				break
			}
		}
		if !hasUser {
			return nil, repository.ErrUserNotFound
		}
	}
	m.books.mu.Lock()
	defer m.books.mu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()

	for i := range m.loans {
		if m.loans[i].ID != loanID {
			continue
		}
		if m.loans[i].UserID != actorUserID && !isAdmin {
			return nil, repository.ErrLoanForbidden
		}
		if m.loans[i].Status != models.LoanStatusBorrowed {
			return nil, repository.ErrLoanAlreadyReturned
		}
		bookIdx := -1
		for j := range m.books.books {
			if m.books.books[j].ID == targetBookID {
				bookIdx = j
				break
			}
		}
		if bookIdx < 0 {
			return nil, repository.ErrBookNotFound
		}
		now := time.Now()
		m.loans[i].Status = models.LoanStatusReturned
		m.loans[i].ReturnedAt = &now
		m.loans[i].ComputeDerived(now)
		m.books.books[bookIdx].Stock++
		copyL := m.loans[i]
		return &copyL, nil
	}
	return nil, repository.ErrLoanNotFound
}

type memBookRepo struct {
	mu     sync.Mutex
	books  []models.Book
	nextID uint
	loans  *memLoanRepo
}

func (m *memBookRepo) FindAll(filter models.BookFilter) ([]models.Book, error) {
	filter.Page = 0
	filter.Limit = 0
	out, _, err := m.FindAllPaged(filter)
	return out, err
}

func (m *memBookRepo) FindAllPaged(filter models.BookFilter) ([]models.Book, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	author := strings.TrimSpace(filter.Author)
	category := strings.TrimSpace(filter.Category)
	search := strings.ToLower(strings.TrimSpace(filter.Search))
	out := make([]models.Book, 0)
	for _, b := range m.books {
		if author != "" && !strings.EqualFold(b.Author, author) {
			continue
		}
		if category != "" && !strings.EqualFold(b.Category, category) {
			continue
		}
		if filter.BookmarkedOnly && !b.IsBookmarked {
			continue
		}
		if filter.LowStockOnly && b.Stock > 5 {
			continue
		}
		if search != "" &&
			!strings.Contains(strings.ToLower(b.Title), search) &&
			!strings.Contains(strings.ToLower(b.Author), search) &&
			!strings.Contains(strings.ToLower(b.Category), search) &&
			!strings.Contains(strings.ToLower(b.ISBN), search) &&
			!strings.Contains(strings.ToLower(b.Description), search) {
			continue
		}
		out = append(out, b)
	}
	switch strings.TrimSpace(filter.Sort) {
	case "stock_asc":
		sort.SliceStable(out, func(i, j int) bool { return out[i].Stock < out[j].Stock })
	case "stock_desc":
		sort.SliceStable(out, func(i, j int) bool { return out[i].Stock > out[j].Stock })
	case "title":
		sort.SliceStable(out, func(i, j int) bool {
			return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title)
		})
	case "newest":
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].PublishYear != out[j].PublishYear {
				return out[i].PublishYear > out[j].PublishYear
			}
			return out[i].ID > out[j].ID
		})
	default:
		sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	}
	total := int64(len(out))
	if filter.Limit > 0 {
		page := filter.Page
		if page < 1 {
			page = 1
		}
		start := (page - 1) * filter.Limit
		if start >= len(out) {
			return []models.Book{}, total, nil
		}
		end := start + filter.Limit
		if end > len(out) {
			end = len(out)
		}
		out = out[start:end]
	}
	return out, total, nil
}

func (m *memBookRepo) GetStats() (*models.BookStats, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	catMap := make(map[string]int)
	stats := models.BookStats{TotalBooks: len(m.books)}
	for _, b := range m.books {
		stats.TotalStock += b.Stock
		if b.IsBookmarked {
			stats.BookmarkedCount++
		}
		if b.Stock <= 5 {
			stats.LowStockCount++
		}
		cat := strings.TrimSpace(b.Category)
		if cat == "" {
			cat = "Umum"
		}
		catMap[cat]++
	}
	stats.Categories = make([]models.CategoryStat, 0, len(catMap))
	for name, count := range catMap {
		stats.Categories = append(stats.Categories, models.CategoryStat{Name: name, Count: count})
	}
	sort.Slice(stats.Categories, func(i, j int) bool {
		if stats.Categories[i].Count != stats.Categories[j].Count {
			return stats.Categories[i].Count > stats.Categories[j].Count
		}
		return stats.Categories[i].Name < stats.Categories[j].Name
	})
	return &stats, nil
}

func (m *memBookRepo) FindByID(id uint) (*models.Book, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.books {
		if b.ID == id {
			copyB := b
			return &copyB, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (m *memBookRepo) Create(book *models.Book) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	book.ID = m.nextID
	m.nextID++
	m.books = append(m.books, *book)
	return nil
}

func (m *memBookRepo) Update(book *models.Book) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.books {
		if m.books[i].ID == book.ID {
			m.books[i] = *book
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}

func (m *memBookRepo) UpdateMetadata(id uint, input *models.Book) (*models.Book, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.books {
		if m.books[i].ID == id {
			m.books[i].Title = input.Title
			m.books[i].Author = input.Author
			m.books[i].Category = input.Category
			m.books[i].Description = input.Description
			m.books[i].ISBN = input.ISBN
			m.books[i].PublishYear = input.PublishYear
			m.books[i].Stock = input.Stock
			copyB := m.books[i]
			return &copyB, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (m *memBookRepo) ToggleBookmark(id uint) (*models.Book, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.books {
		if m.books[i].ID == id {
			m.books[i].IsBookmarked = !m.books[i].IsBookmarked
			copyB := m.books[i]
			return &copyB, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (m *memBookRepo) AdjustStock(id uint, delta int) (*models.Book, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.books {
		if m.books[i].ID == id {
			if m.books[i].Stock+delta < 0 {
				return nil, repository.ErrInsufficientStock
			}
			m.books[i].Stock += delta
			copyB := m.books[i]
			return &copyB, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (m *memBookRepo) UpdatePDF(id uint, pdfName string, pdfSize int64, pdfFile string) (*models.Book, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.books {
		if m.books[i].ID == id {
			m.books[i].PdfName = pdfName
			m.books[i].PdfSize = pdfSize
			m.books[i].PdfFile = pdfFile
			copyB := m.books[i]
			return &copyB, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (m *memBookRepo) Delete(id uint) (int64, error) {
	deleted, err := m.DeleteAtomic(id)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return 0, nil
		}
		return 0, err
	}
	if deleted != nil {
		return 1, nil
	}
	return 0, nil
}

func (m *memBookRepo) DeleteAtomic(id uint) (*models.Book, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.loans != nil {
		m.loans.mu.Lock()
		defer m.loans.mu.Unlock()
		for _, l := range m.loans.loans {
			if l.BookID == id {
				return nil, repository.ErrBookHasLoans
			}
		}
	}
	for i := range m.books {
		if m.books[i].ID == id {
			deleted := m.books[i]
			m.books = append(m.books[:i], m.books[i+1:]...)
			return &deleted, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

var (
	testUsers *memUserRepo
	testBooks *memBookRepo
	testLoans *memLoanRepo
)

func init() {
	gin.SetMode(gin.TestMode)
}

func resetData() {
	adminHash, _ := middleware.HashPassword("admin123")
	lysonHash, _ := middleware.HashPassword("password123")
	testUsers = &memUserRepo{
		nextID: 3,
		users: []models.User{
			{ID: 1, Username: "admin", Password: adminHash, FullName: "Administrator", Role: "Admin"},
			{ID: 2, Username: "lyson", Password: lysonHash, FullName: "Lyson Manik", Role: "Mahasiswa"},
		},
	}
	testBooks = &memBookRepo{
		nextID: 3,
		books: []models.Book{
			{ID: 1, Title: "Belajar Go", Author: "Ayu", ISBN: "978-602-001-A", PublishYear: 2023, Stock: 15},
			{ID: 2, Title: "Web API dengan Gin", Author: "Bima", ISBN: "978-602-002-B", PublishYear: 2024, Stock: 12},
		},
	}
	testLoans = &memLoanRepo{nextID: 1, loans: []models.Loan{}, users: testUsers, books: testBooks}
	testBooks.loans = testLoans
}

func mergeTestCookies(existing, incoming []*http.Cookie) []*http.Cookie {
	jar := make(map[string]*http.Cookie)
	for _, ck := range existing {
		jar[ck.Name] = ck
	}
	for _, ck := range incoming {
		if ck.MaxAge < 0 || ck.Value == "" {
			delete(jar, ck.Name)
		} else {
			jar[ck.Name] = ck
		}
	}
	out := make([]*http.Cookie, 0, len(jar))
	for _, ck := range jar {
		out = append(out, ck)
	}
	return out
}

func fetchCSRFToken(t *testing.T, r *gin.Engine, cookies []*http.Cookie) (string, []*http.Cookie) {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/csrf", nil)
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/csrf status = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	res := decode(t, w)
	tok, _ := res["csrf_token"].(string)
	if tok == "" {
		t.Fatalf("GET /api/csrf mengembalikan csrf_token kosong: %+v", res)
	}
	return tok, mergeTestCookies(cookies, w.Result().Cookies())
}

func doRequestWithCSRF(t *testing.T, r *gin.Engine, method, path, body string, cookies []*http.Cookie, csrfToken string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if csrfToken != "" {
		req.Header.Set(middleware.CSRFHeaderName, csrfToken)
	}
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func doPublicAuthPost(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := setupRouterWithAllRepos(testUsers, testBooks, testLoans, "uploads/pdfs")
	csrfTok, cookies := fetchCSRFToken(t, r, nil)
	return doRequestWithCSRF(t, r, method, path, body, cookies, csrfTok)
}

func doRequest(method, path, body string, token string) *httptest.ResponseRecorder {
	r := setupRouterWithAllRepos(testUsers, testBooks, testLoans, "uploads/pdfs")
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func decode(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var res map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("response bukan JSON valid: %v (body: %s)", err, w.Body.String())
	}
	return res
}

func getTestToken(t *testing.T) string {
	user, err := testUsers.FindByUsername("admin")
	if err != nil {
		t.Fatalf("gagal mencari user admin: %v", err)
	}
	token, err := middleware.GenerateToken(*user)
	if err != nil {
		t.Fatalf("gagal generate token: %v", err)
	}
	return token
}

func TestHealth(t *testing.T) {
	resetData()
	w := doRequest("GET", "/health", "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestReleaseMetadataDefaultsAndEndpoint(t *testing.T) {
	oldVersion, oldCommit, oldTime := version, gitCommit, buildTime
	t.Cleanup(func() { version, gitCommit, buildTime = oldVersion, oldCommit, oldTime })

	// 1. Verify actual unmodified package-level default initializers before any mutation.
	if oldVersion != "dev" || oldCommit != "unknown" || oldTime != "unknown" {
		t.Fatalf("unexpected package default initializers: version=%q gitCommit=%q buildTime=%q", oldVersion, oldCommit, oldTime)
	}
	if got := getReleaseMetadata(); got != (releaseMetadata{Version: "dev", GitCommit: "unknown", BuildTime: "unknown"}) {
		t.Fatalf("default metadata = %+v", got)
	}

	// 2. Verify empty/whitespace-only metadata normalizes safely back to defaults.
	version, gitCommit, buildTime = "", "   ", "\t"
	if got := getReleaseMetadata(); got != (releaseMetadata{Version: "dev", GitCommit: "unknown", BuildTime: "unknown"}) {
		t.Fatalf("empty fallback metadata = %+v", got)
	}

	// 3. Verify injected metadata and /version endpoint contract & headers.
	version, gitCommit, buildTime = "1.2.3", "abc123", "2026-11-30T00:00:00Z"
	got := getReleaseMetadata()
	if got.Version != "1.2.3" || got.GitCommit != "abc123" || got.BuildTime != "2026-11-30T00:00:00Z" {
		t.Fatalf("injected metadata = %+v", got)
	}

	r := setupRouterWithRepos(testUsers, testBooks)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/version", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("/version status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("/version Content-Type = %q, want application/json*", ct)
	}
	if gotHeader := w.Header().Get("X-Content-Type-Options"); gotHeader != "nosniff" {
		t.Fatalf("/version X-Content-Type-Options = %q, want nosniff", gotHeader)
	}
	if gotHeader := w.Header().Get("X-Frame-Options"); gotHeader != "DENY" {
		t.Fatalf("/version X-Frame-Options = %q, want DENY", gotHeader)
	}
	if gotHeader := w.Header().Get("Referrer-Policy"); gotHeader != "strict-origin-when-cross-origin" {
		t.Fatalf("/version Referrer-Policy = %q, want strict-origin-when-cross-origin", gotHeader)
	}
	if w.Header().Get("Permissions-Policy") == "" || w.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("/version missing expected security headers: Permissions-Policy=%q CSP=%q",
			w.Header().Get("Permissions-Policy"), w.Header().Get("Content-Security-Policy"))
	}

	// Assert exact JSON key set (no unexpected/extra fields).
	var raw map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatalf("/version invalid JSON: %v", err)
	}
	if len(raw) != 3 {
		t.Fatalf("/version JSON key count = %d (%v), want exactly 3", len(raw), raw)
	}
	if raw["version"] != "1.2.3" || raw["gitCommit"] != "abc123" || raw["buildTime"] != "2026-11-30T00:00:00Z" {
		t.Fatalf("/version JSON fields = %+v", raw)
	}

	var response releaseMetadata
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response != got {
		t.Fatalf("/version response = %+v, err=%v", response, err)
	}
	for _, forbidden := range []string{"secret", "database", "password", "C:\\"} {
		if strings.Contains(strings.ToLower(w.Body.String()), strings.ToLower(forbidden)) {
			t.Fatalf("/version exposed unexpected sensitive marker %q", forbidden)
		}
	}
}

func TestLogReleaseMetadata(t *testing.T) {
	oldVersion, oldCommit, oldTime := version, gitCommit, buildTime
	oldOut := log.Writer()
	t.Cleanup(func() {
		version, gitCommit, buildTime = oldVersion, oldCommit, oldTime
		log.SetOutput(oldOut)
	})

	var buf bytes.Buffer
	log.SetOutput(&buf)
	version, gitCommit, buildTime = "1.2.3", "abc1234", "2026-11-30T14:30:00Z"
	logReleaseMetadata()

	logged := buf.String()
	want := "Release metadata: version=1.2.3 git_commit=abc1234 build_time=2026-11-30T14:30:00Z"
	if !strings.Contains(logged, want) {
		t.Fatalf("startup log = %q, want substring %q", logged, want)
	}
	for _, forbidden := range []string{"secret", "password", "token"} {
		if strings.Contains(strings.ToLower(logged), forbidden) {
			t.Fatalf("startup log exposed unexpected sensitive marker %q", forbidden)
		}
	}
}

func TestLoginSuccess(t *testing.T) {
	resetData()
	w := doPublicAuthPost(t, "POST", "/api/login", `{"username":"admin","password":"admin123"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	res := decode(t, w)
	if res["status"] != "success" {
		t.Fatalf("status = %v, want success", res["status"])
	}
	if res["token"] == nil || res["token"] == "" {
		t.Fatalf("token tidak boleh kosong")
	}
}

func TestLoginInvalidPassword(t *testing.T) {
	resetData()
	w := doPublicAuthPost(t, "POST", "/api/login", `{"username":"admin","password":"password-salah"}`)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	res := decode(t, w)
	if res["message"] != "Username atau password salah" {
		t.Fatalf("message = %v, want generic error", res["message"])
	}
}

func TestLoginUserNotFound(t *testing.T) {
	resetData()
	w := doPublicAuthPost(t, "POST", "/api/login", `{"username":"tidak-ada","password":"password-apapun"}`)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	res := decode(t, w)
	if res["message"] != "Username atau password salah" {
		t.Fatalf("message = %v, want generic error", res["message"])
	}
}

func TestLoginEmptyValidation(t *testing.T) {
	resetData()
	w := doPublicAuthPost(t, "POST", "/api/login", `{"username":"   ","password":""}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestBooksRouteWithoutAuth(t *testing.T) {
	resetData()
	w := doRequest("GET", "/api/books", "", "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 Unauthorized", w.Code)
	}
}

func TestGetBooksWithAuth(t *testing.T) {
	resetData()
	token := getTestToken(t)
	w := doRequest("GET", "/api/books", "", token)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	res := decode(t, w)
	if res["count"].(float64) != 2 {
		t.Fatalf("count = %v, want 2", res["count"])
	}
}

func TestCreateBookWithAuth(t *testing.T) {
	resetData()
	token := getTestToken(t)
	w := doRequest("POST", "/api/books", `{"title":"Buku Modular","author":"Lyson Manik","isbn":"978-000","publish_year":2026,"stock":10}`, token)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", w.Code)
	}
	data := decode(t, w)["data"].(map[string]any)
	if data["id"].(float64) != 3 {
		t.Fatalf("id = %v, want 3", data["id"])
	}
}

func TestLogout(t *testing.T) {
	resetData()
	// POST /api/logout wajib terautentikasi (401 jika tanpa auth)
	wUnauth := doRequest("POST", "/api/logout", "", "")
	if wUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated POST /api/logout status = %d, want 401", wUnauth.Code)
	}
	// Bearer-only authenticated logout berhasil (200)
	token := getTestToken(t)
	wAuth := doRequest("POST", "/api/logout", "", token)
	if wAuth.Code != http.StatusOK {
		t.Fatalf("authenticated POST /api/logout status = %d, want 200", wAuth.Code)
	}
}

// --- Opsi A (RED tests) ---

func TestJWTSecretNotHardcodedPublicString(t *testing.T) {
	resetData()
	tokenStr := getTestToken(t)
	_, err := jwt.Parse(tokenStr, func(token *jwt.Token) (any, error) {
		return []byte("super-secret-jwt-key-pabwe-gin-books-2026"), nil
	})
	if err == nil {
		t.Fatalf("token masih bisa diverifikasi dengan hardcoded secret publik")
	}
}

func TestBooksTemplateAvoidsUnsafeInnerHTMLAndInlineOnclick(t *testing.T) {
	raw, err := os.ReadFile("templates/books.html")
	if err != nil {
		t.Fatalf("gagal membaca templates/books.html: %v", err)
	}
	html := string(raw)
	if strings.Contains(html, "tr.innerHTML") {
		t.Fatalf("templates/books.html masih menggunakan tr.innerHTML yang rentan XSS")
	}
	if strings.Contains(html, "onclick=\"openEditModal(") {
		t.Fatalf("templates/books.html masih menggunakan inline onclick yang rentan kutip/XSS")
	}
}

// --- Opsi B (Validation & Full CRUD / Me tests) ---

func TestCreateBookNegativeStock(t *testing.T) {
	resetData()
	token := getTestToken(t)
	w := doRequest("POST", "/api/books", `{"title":"Buku Minus","author":"Tester","stock":-5}`, token)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 untuk stock negatif", w.Code)
	}
}

func TestCreateBookInvalidPublishYear(t *testing.T) {
	resetData()
	token := getTestToken(t)
	w := doRequest("POST", "/api/books", `{"title":"Buku Tahun Aneh","author":"Tester","publish_year":1500,"stock":1}`, token)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 untuk publish_year di luar 1900-2100", w.Code)
	}
}

func TestGetBookByIDSuccessAndNotFound(t *testing.T) {
	resetData()
	token := getTestToken(t)

	w := doRequest("GET", "/api/books/1", "", token)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	data := decode(t, w)["data"].(map[string]any)
	if data["title"] != "Belajar Go" {
		t.Fatalf("title = %v, want Belajar Go", data["title"])
	}

	w404 := doRequest("GET", "/api/books/999", "", token)
	if w404.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w404.Code)
	}
}

func TestUpdateBookSuccessAndNotFound(t *testing.T) {
	resetData()
	token := getTestToken(t)

	w := doRequest("PUT", "/api/books/1", `{"title":"Belajar Go v2","author":"Ayu","isbn":"978-602-001-A","publish_year":2026,"stock":20}`, token)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	data := decode(t, w)["data"].(map[string]any)
	if data["title"] != "Belajar Go v2" || data["stock"].(float64) != 20 {
		t.Fatalf("data update tidak sesuai: %+v", data)
	}

	w404 := doRequest("PUT", "/api/books/999", `{"title":"X","author":"Y","stock":1}`, token)
	if w404.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w404.Code)
	}
}

func TestDeleteBookSuccessAndNotFound(t *testing.T) {
	resetData()
	token := getTestToken(t)

	w := doRequest("DELETE", "/api/books/2", "", token)
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", w.Code)
	}

	w404 := doRequest("DELETE", "/api/books/2", "", token)
	if w404.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 setelah terhapus", w404.Code)
	}
}

func TestMeWithAuth(t *testing.T) {
	resetData()
	token := getTestToken(t)

	w := doRequest("GET", "/api/me", "", token)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	data := decode(t, w)["data"].(map[string]any)
	if data["username"] != "admin" {
		t.Fatalf("username = %v, want admin", data["username"])
	}
}

// --- Opsi C (RED tests: Register & Search) ---

func TestRegisterSuccessAndLogin(t *testing.T) {
	resetData()
	w := doPublicAuthPost(t, "POST", "/api/register", `{"username":"budi","password":"secret123","full_name":"Budi Santoso"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body: %s)", w.Code, w.Body.String())
	}
	data := decode(t, w)["data"].(map[string]any)
	if data["username"] != "budi" || data["role"] != "User" {
		t.Fatalf("unexpected register data: %+v", data)
	}
	if _, hasPwd := data["password"]; hasPwd {
		t.Fatalf("password tidak boleh dikembalikan di response register")
	}

	wLogin := doPublicAuthPost(t, "POST", "/api/login", `{"username":"budi","password":"secret123"}`)
	if wLogin.Code != http.StatusOK {
		t.Fatalf("user baru gagal login: status = %d", wLogin.Code)
	}
}

func TestRegisterDuplicateAndValidation(t *testing.T) {
	resetData()
	wDup := doPublicAuthPost(t, "POST", "/api/register", `{"username":"admin","password":"secret123","full_name":"Fake"}`)
	if wDup.Code != http.StatusConflict {
		t.Fatalf("duplicate status = %d, want 409", wDup.Code)
	}

	wShort := doPublicAuthPost(t, "POST", "/api/register", `{"username":"baru","password":"123"}`)
	if wShort.Code != http.StatusBadRequest {
		t.Fatalf("short password status = %d, want 400", wShort.Code)
	}
}

func TestGetBooksSearchQuery(t *testing.T) {
	resetData()
	token := getTestToken(t)
	w := doRequest("GET", "/api/books?q=Gin", "", token)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	res := decode(t, w)
	if res["count"].(float64) != 1 {
		t.Fatalf("count = %v, want 1 buku yang judul/penulisnya cocok dengan 'Gin'", res["count"])
	}
}

// --- Phase 2: Session Cookie, Edge Cases, & Template Polish ---

func doRequestWithCookies(r *gin.Engine, method, path, body string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestSessionCookieAuthAndLogout(t *testing.T) {
	resetData()
	r := setupRouterWithRepos(testUsers, testBooks)

	preCSRF, preCookies := fetchCSRFToken(t, r, nil)
	wLogin := doRequestWithCSRF(t, r, "POST", "/api/login", `{"username":"lyson","password":"password123"}`, preCookies, preCSRF)
	if wLogin.Code != http.StatusOK {
		t.Fatalf("login status = %d, want 200 (%s)", wLogin.Code, wLogin.Body.String())
	}
	cookies := mergeTestCookies(preCookies, wLogin.Result().Cookies())
	if len(cookies) == 0 {
		t.Fatalf("login harus menyetel cookie session/auth")
	}

	wBooks := doRequestWithCookies(r, "GET", "/api/books", "", cookies)
	if wBooks.Code != http.StatusOK {
		t.Fatalf("GET /api/books via cookie status = %d, want 200", wBooks.Code)
	}

	postCSRF, cookies := fetchCSRFToken(t, r, cookies)
	wLogout := doRequestWithCSRF(t, r, "POST", "/api/logout", "", cookies, postCSRF)
	if wLogout.Code != http.StatusOK {
		t.Fatalf("logout status = %d, want 200 (%s)", wLogout.Code, wLogout.Body.String())
	}

	// Terapkan cookie hasil logout (termasuk MaxAge=-1 yang menghapus kedua cookie)
	afterCookies := mergeTestCookies(cookies, wLogout.Result().Cookies())
	if len(afterCookies) != 0 {
		t.Fatalf("semua cookie autentikasi harus terhapus pasca logout, tersisa %d", len(afterCookies))
	}

	wAfter := doRequestWithCookies(r, "GET", "/api/books", "", afterCookies)
	if wAfter.Code != http.StatusUnauthorized {
		t.Fatalf("akses setelah logout status = %d, want 401", wAfter.Code)
	}
}

func TestBookValidationAndFilterEdgeCases(t *testing.T) {
	resetData()
	token := getTestToken(t)

	if w := doRequest("GET", "/api/books/abc", "", token); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid id status = %d, want 400", w.Code)
	}
	if w := doRequest("PUT", "/api/books/1", `{"title":"Valid","author":"Ayu","stock":-1}`, token); w.Code != http.StatusBadRequest {
		t.Fatalf("negative stock on update status = %d, want 400", w.Code)
	}
	if w := doRequest("POST", "/api/books", `{"title":"   ","author":"Ayu"}`, token); w.Code != http.StatusBadRequest {
		t.Fatalf("whitespace title status = %d, want 400", w.Code)
	}
	if w := doRequest("POST", "/api/books", `{rusak`, token); w.Code != http.StatusBadRequest {
		t.Fatalf("malformed json status = %d, want 400", w.Code)
	}
	wAuthor := doRequest("GET", "/api/books?author=ayu", "", token)
	if wAuthor.Code != http.StatusOK || decode(t, wAuthor)["count"].(float64) != 1 {
		t.Fatalf("author filter gagal: code=%d body=%s", wAuthor.Code, wAuthor.Body.String())
	}
	if w := doRequest("GET", "/api/tidak-ada", "", token); w.Code != http.StatusNotFound {
		t.Fatalf("unknown route status = %d, want 404", w.Code)
	}
}

func TestTemplatesPolishAndRegisterFlow(t *testing.T) {
	booksHTMLRaw, err := os.ReadFile("templates/books.html")
	if err != nil {
		t.Fatalf("gagal membaca templates/books.html: %v", err)
	}
	booksJSRaw, err := os.ReadFile("static/js/books.js")
	if err != nil {
		t.Fatalf("gagal membaca static/js/books.js: %v", err)
	}
	booksAll := string(booksHTMLRaw) + "\n" + string(booksJSRaw)
	if strings.Contains(booksAll, "includes('localhost:8080')") {
		t.Fatalf("API_BASE masih hardcoded ke localhost:8080")
	}
	if !strings.Contains(booksAll, "err.message || 'Gagal memperbarui buku'") {
		t.Fatalf("editBookForm belum menampilkan pesan error JSON dari server")
	}
	if !strings.Contains(booksAll, "searchInput") || !strings.Contains(booksAll, "Enter") {
		t.Fatalf("searchInput belum mendukung tombol Enter")
	}
	if strings.Contains(string(booksHTMLRaw), "onclick=") {
		t.Fatalf("templates/books.html masih mengandung inline onclick yang melanggar CSP")
	}

	loginHTMLRaw, err := os.ReadFile("templates/login.html")
	if err != nil {
		t.Fatalf("gagal membaca templates/login.html: %v", err)
	}
	loginJSRaw, err := os.ReadFile("static/js/login.js")
	if err != nil {
		t.Fatalf("gagal membaca static/js/login.js: %v", err)
	}
	if !strings.Contains(string(loginJSRaw), "/api/register") {
		t.Fatalf("static/js/login.js belum memiliki alur registrasi (/api/register)")
	}
	if strings.Contains(string(loginHTMLRaw), "onclick=") {
		t.Fatalf("templates/login.html masih mengandung inline onclick yang melanggar CSP")
	}

	if _, err := os.Stat("static/vendor/three.module.min.js"); err != nil {
		t.Fatalf("Three.js harus di-self-host di static/vendor/three.module.min.js: %v", err)
	}
}

// --- Phase 3 (RED tests: Bookmarks, Stock Delta, Category Filter, Static Assets) ---

func TestToggleBookmarkAndFilter(t *testing.T) {
	resetData()
	token := getTestToken(t)

	w := doRequest("PATCH", "/api/books/1/bookmark", "", token)
	if w.Code != http.StatusOK {
		t.Fatalf("bookmark status = %d, want 200 (body: %s)", w.Code, w.Body.String())
	}
	data := decode(t, w)["data"].(map[string]any)
	if data["is_bookmarked"] != true {
		t.Fatalf("is_bookmarked = %v, want true", data["is_bookmarked"])
	}

	wOnly := doRequest("GET", "/api/books?bookmarked=true", "", token)
	if wOnly.Code != http.StatusOK || decode(t, wOnly)["count"].(float64) != 1 {
		t.Fatalf("bookmarked filter gagal: code=%d body=%s", wOnly.Code, wOnly.Body.String())
	}

	w404 := doRequest("PATCH", "/api/books/999/bookmark", "", token)
	if w404.Code != http.StatusNotFound {
		t.Fatalf("bookmark unknown id = %d, want 404", w404.Code)
	}
}

func TestAdjustBookStock(t *testing.T) {
	resetData()
	token := getTestToken(t)

	w := doRequest("PATCH", "/api/books/1/stock", `{"delta":-5}`, token)
	if w.Code != http.StatusOK {
		t.Fatalf("stock adjust status = %d, want 200 (body: %s)", w.Code, w.Body.String())
	}
	data := decode(t, w)["data"].(map[string]any)
	if data["stock"].(float64) != 10 {
		t.Fatalf("stock = %v, want 10", data["stock"])
	}

	wBad := doRequest("PATCH", "/api/books/1/stock", `{"delta":-50}`, token)
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("negative resulting stock = %d, want 400", wBad.Code)
	}
}

func TestStaticLogoAndFaviconServed(t *testing.T) {
	resetData()
	if w := doRequest("GET", "/static/gin-books-white.svg", "", ""); w.Code != http.StatusOK {
		t.Fatalf("static logo status = %d, want 200", w.Code)
	}
	if w := doRequest("GET", "/static/favicon.ico", "", ""); w.Code != http.StatusOK {
		t.Fatalf("static favicon status = %d, want 200", w.Code)
	}
}

// --- Phase 4 (RED tests: Stats, Sort/LowStock Filter, CSV Export, Security Headers) ---

func TestBookStatsEndpoint(t *testing.T) {
	resetData()
	token := getTestToken(t)

	// Tambah buku stok menipis dan terbookmark
	wCreate := doRequest("POST", "/api/books", `{"title":"Algoritma","author":"Citra","category":"Algoritma","stock":3}`, token)
	if wCreate.Code != http.StatusCreated {
		t.Fatalf("create book gagal: %d %s", wCreate.Code, wCreate.Body.String())
	}
	_ = doRequest("PATCH", "/api/books/1/bookmark", "", token)

	w := doRequest("GET", "/api/books/stats", "", token)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/books/stats = %d, want 200 (body: %s)", w.Code, w.Body.String())
	}
	data := decode(t, w)["data"].(map[string]any)
	if data["total_books"].(float64) != 3 {
		t.Fatalf("total_books = %v, want 3", data["total_books"])
	}
	if data["total_stock"].(float64) != 30 {
		t.Fatalf("total_stock = %v, want 30", data["total_stock"])
	}
	if data["bookmarked_count"].(float64) != 1 {
		t.Fatalf("bookmarked_count = %v, want 1", data["bookmarked_count"])
	}
	if data["low_stock_count"].(float64) != 1 {
		t.Fatalf("low_stock_count = %v, want 1", data["low_stock_count"])
	}
}

func TestBookSortAndLowStockFilter(t *testing.T) {
	resetData()
	token := getTestToken(t)
	_ = doRequest("POST", "/api/books", `{"title":"Algoritma Inti","author":"Citra","category":"Algoritma","stock":2}`, token)

	wLow := doRequest("GET", "/api/books?low_stock=true", "", token)
	if wLow.Code != http.StatusOK || decode(t, wLow)["count"].(float64) != 1 {
		t.Fatalf("low_stock filter gagal: code=%d body=%s", wLow.Code, wLow.Body.String())
	}

	wSort := doRequest("GET", "/api/books?sort=stock_asc", "", token)
	if wSort.Code != http.StatusOK {
		t.Fatalf("sort stock_asc gagal: code=%d", wSort.Code)
	}
	items := decode(t, wSort)["data"].([]any)
	first := items[0].(map[string]any)
	if first["title"] != "Algoritma Inti" {
		t.Fatalf("first book stock_asc = %v, want Algoritma Inti", first["title"])
	}
}

func TestExportBooksCSV(t *testing.T) {
	resetData()
	token := getTestToken(t)
	_ = doRequest("POST", "/api/books", `{"title":"=CMD()","author":"Citra","stock":1}`, token)

	w := doRequest("GET", "/api/books/export", "", token)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/books/export = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("Content-Type = %q, want text/csv", w.Header().Get("Content-Type"))
	}
	body := w.Body.String()
	if !strings.Contains(body, "ID,Judul,Penulis,Kategori,ISBN,Tahun,Stok,Bookmark") {
		t.Fatalf("CSV header tidak sesuai: %s", body)
	}
	if strings.Contains(body, ",=CMD(),") || !strings.Contains(body, "'=CMD()") {
		t.Fatalf("CSV tidak menetralkan formula injection: %s", body)
	}
}

func TestSecurityHeadersPresent(t *testing.T) {
	resetData()
	w := doRequest("GET", "/health", "", "")
	if w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", w.Header().Get("X-Content-Type-Options"))
	}
	if w.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("X-Frame-Options = %q, want DENY", w.Header().Get("X-Frame-Options"))
	}
}

func makePDFRequest(t *testing.T, router http.Handler, method, path, fieldName, filename string, content []byte, token string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile(fieldName, filename)
	if err != nil {
		t.Fatalf("gagal membuat form file: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("gagal menulis isi file: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("gagal menutup multipart writer: %v", err)
	}

	req := httptest.NewRequest(method, path, &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestUploadBookPDF_Success(t *testing.T) {
	resetData()
	pdfDir := t.TempDir()
	router := setupRouterWithReposAndPDFDir(testUsers, testBooks, pdfDir)
	token := getTestToken(t)
	pdfBytes := []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n%%EOF\n")

	w := makePDFRequest(t, router, "POST", "/api/books/1/pdf", "pdf", "../panduan-go.pdf", pdfBytes, token)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/books/1/pdf = %d (%s), want 200", w.Code, w.Body.String())
	}

	res := decode(t, w)
	data, ok := res["data"].(map[string]any)
	if !ok {
		t.Fatalf("field data tidak valid: %v", res)
	}
	if data["pdf_name"] != "panduan-go.pdf" {
		t.Fatalf("pdf_name = %v, want panduan-go.pdf", data["pdf_name"])
	}
	if _, exposed := data["pdf_file"]; exposed {
		t.Fatalf("path internal disk pdf_file tidak boleh terekspos ke JSON")
	}

	reqGet := httptest.NewRequest("GET", "/api/books/1/pdf", nil)
	reqGet.Header.Set("Authorization", "Bearer "+token)
	wGet := httptest.NewRecorder()
	router.ServeHTTP(wGet, reqGet)
	if wGet.Code != http.StatusOK {
		t.Fatalf("GET /api/books/1/pdf = %d, want 200", wGet.Code)
	}
	if !strings.Contains(wGet.Header().Get("Content-Type"), "application/pdf") {
		t.Fatalf("Content-Type = %q, want application/pdf", wGet.Header().Get("Content-Type"))
	}
	if !bytes.Equal(wGet.Body.Bytes(), pdfBytes) {
		t.Fatalf("isi PDF yang diunduh tidak sama")
	}

	reqDl := httptest.NewRequest("GET", "/api/books/1/pdf?download=1", nil)
	reqDl.Header.Set("Authorization", "Bearer "+token)
	wDl := httptest.NewRecorder()
	router.ServeHTTP(wDl, reqDl)
	if !strings.Contains(wDl.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("Content-Disposition = %q, want attachment", wDl.Header().Get("Content-Disposition"))
	}
}

func TestUploadBookPDF_InvalidFileRejected(t *testing.T) {
	resetData()
	router := setupRouterWithReposAndPDFDir(testUsers, testBooks, t.TempDir())
	token := getTestToken(t)

	w := makePDFRequest(t, router, "POST", "/api/books/1/pdf", "pdf", "palsu.pdf", []byte("bukan pdf valid"), token)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("POST non-PDF = %d, want 400", w.Code)
	}
}

func TestUploadBookPDF_Unauthorized(t *testing.T) {
	resetData()
	router := setupRouterWithReposAndPDFDir(testUsers, testBooks, t.TempDir())
	pdfBytes := []byte("%PDF-1.4\n%%EOF\n")

	w := makePDFRequest(t, router, "POST", "/api/books/1/pdf", "pdf", "auth.pdf", pdfBytes, "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("POST tanpa token = %d, want 401", w.Code)
	}
}

func TestDeleteBookPDF_AndBookCleanup(t *testing.T) {
	resetData()
	pdfDir := t.TempDir()
	router := setupRouterWithReposAndPDFDir(testUsers, testBooks, pdfDir)
	token := getTestToken(t)
	pdfBytes := []byte("%PDF-1.4\n%%EOF\n")

	wUpload := makePDFRequest(t, router, "POST", "/api/books/1/pdf", "pdf", "bersih.pdf", pdfBytes, token)
	if wUpload.Code != http.StatusOK {
		t.Fatalf("upload awal gagal: %d", wUpload.Code)
	}

	entries, err := os.ReadDir(pdfDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 PDF file on disk, got %d (err=%v)", len(entries), err)
	}

	reqDelPDF := httptest.NewRequest("DELETE", "/api/books/1/pdf", nil)
	reqDelPDF.Header.Set("Authorization", "Bearer "+token)
	wDelPDF := httptest.NewRecorder()
	router.ServeHTTP(wDelPDF, reqDelPDF)
	if wDelPDF.Code != http.StatusOK {
		t.Fatalf("DELETE /api/books/1/pdf = %d, want 200", wDelPDF.Code)
	}
	entriesAfterPDFDel, _ := os.ReadDir(pdfDir)
	if len(entriesAfterPDFDel) != 0 {
		t.Fatalf("file PDF di disk seharusnya sudah terhapus, tersisa %d", len(entriesAfterPDFDel))
	}

	// Upload ulang lalu hapus bukunya: file PDF pada disk wajib ikut terhapus.
	wUpload2 := makePDFRequest(t, router, "POST", "/api/books/1/pdf", "pdf", "hapus-buku.pdf", pdfBytes, token)
	if wUpload2.Code != http.StatusOK {
		t.Fatalf("upload kedua gagal: %d", wUpload2.Code)
	}
	entries2, _ := os.ReadDir(pdfDir)
	if len(entries2) != 1 {
		t.Fatalf("expected 1 file before book delete, got %d", len(entries2))
	}

	reqDelBook := httptest.NewRequest("DELETE", "/api/books/1", nil)
	reqDelBook.Header.Set("Authorization", "Bearer "+token)
	wDelBook := httptest.NewRecorder()
	router.ServeHTTP(wDelBook, reqDelBook)
	if wDelBook.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/books/1 = %d, want 204", wDelBook.Code)
	}
	leftover, _ := filepath.Glob(filepath.Join(pdfDir, "*.pdf"))
	if len(leftover) != 0 {
		t.Fatalf("file PDF masih tersisa setelah buku dihapus: %v", leftover)
	}
}

func getTokenFor(t *testing.T, username string) string {
	t.Helper()
	user, err := testUsers.FindByUsername(username)
	if err != nil {
		t.Fatalf("gagal mencari user %s: %v", username, err)
	}
	token, err := middleware.GenerateToken(*user)
	if err != nil {
		t.Fatalf("gagal generate token %s: %v", username, err)
	}
	return token
}

func TestRBAC_MemberForbiddenFromCatalogMutation(t *testing.T) {
	resetData()
	memberToken := getTokenFor(t, "lyson")

	// Member boleh membaca katalog, bookmark, dan meminjam
	if w := doRequest("GET", "/api/books", "", memberToken); w.Code != http.StatusOK {
		t.Fatalf("member GET /api/books = %d, want 200", w.Code)
	}
	if w := doRequest("PATCH", "/api/books/1/bookmark", "", memberToken); w.Code != http.StatusOK {
		t.Fatalf("member PATCH bookmark = %d, want 200", w.Code)
	}

	// Member DILARANG memutasi buku/stok/PDF (403 Forbidden)
	if w := doRequest("POST", "/api/books", `{"title":"Ilegal","author":"X","stock":1}`, memberToken); w.Code != http.StatusForbidden {
		t.Fatalf("member POST /api/books = %d, want 403", w.Code)
	}
	if w := doRequest("PUT", "/api/books/1", `{"title":"Ilegal","author":"X","stock":1}`, memberToken); w.Code != http.StatusForbidden {
		t.Fatalf("member PUT /api/books/1 = %d, want 403", w.Code)
	}
	if w := doRequest("PATCH", "/api/books/1/stock", `{"delta":1}`, memberToken); w.Code != http.StatusForbidden {
		t.Fatalf("member PATCH stock = %d, want 403", w.Code)
	}
	if w := doRequest("DELETE", "/api/books/1", "", memberToken); w.Code != http.StatusForbidden {
		t.Fatalf("member DELETE /api/books/1 = %d, want 403", w.Code)
	}
}

func TestUpdateProfilePersistence(t *testing.T) {
	resetData()
	memberToken := getTokenFor(t, "lyson")

	wPut := doRequest("PUT", "/api/me/profile", `{
		"full_name":"Lyson P. Manik",
		"card_handle":"@lysondev",
		"card_role":"Mahasiswa Aktif",
		"card_org":"Institut Teknologi Del",
		"card_motto":"Membaca setiap hari."
	}`, memberToken)
	if wPut.Code != http.StatusOK {
		t.Fatalf("PUT /api/me/profile = %d (%s), want 200", wPut.Code, wPut.Body.String())
	}

	wMe := doRequest("GET", "/api/me", "", memberToken)
	if wMe.Code != http.StatusOK {
		t.Fatalf("GET /api/me = %d, want 200", wMe.Code)
	}
	data := decode(t, wMe)["data"].(map[string]any)
	if data["full_name"] != "Lyson P. Manik" || data["card_handle"] != "lysondev" || data["card_org"] != "Institut Teknologi Del" {
		t.Fatalf("profil tidak tersimpan persisten: %+v", data)
	}
}

func TestBorrowAndReturnBookFlow(t *testing.T) {
	resetData()
	adminToken := getTokenFor(t, "admin")
	memberToken := getTokenFor(t, "lyson")

	// Pinjam buku #1 (stok awal 15 -> 14)
	wBorrow := doRequest("POST", "/api/loans", `{"book_id":1,"days":7}`, memberToken)
	if wBorrow.Code != http.StatusCreated {
		t.Fatalf("POST /api/loans = %d (%s), want 201", wBorrow.Code, wBorrow.Body.String())
	}
	loanData := decode(t, wBorrow)["data"].(map[string]any)
	if loanData["status"] != "borrowed" {
		t.Fatalf("loan status = %v, want borrowed", loanData["status"])
	}

	// Pinjam buku yang sama sebelum dikembalikan wajib ditolak (400)
	if wDup := doRequest("POST", "/api/loans", `{"book_id":1}`, memberToken); wDup.Code != http.StatusBadRequest {
		t.Fatalf("duplicate borrow = %d, want 400", wDup.Code)
	}

	// Cek stok berkurang menjadi 14
	wBookAfterBorrow := doRequest("GET", "/api/books/1", "", memberToken)
	if stock := decode(t, wBookAfterBorrow)["data"].(map[string]any)["stock"].(float64); stock != 14 {
		t.Fatalf("stock after borrow = %v, want 14", stock)
	}

	// Daftar pinjaman member hanya milik dirinya, admin bisa melihat
	if wList := doRequest("GET", "/api/loans", "", memberToken); wList.Code != http.StatusOK || decode(t, wList)["count"].(float64) != 1 {
		t.Fatalf("GET /api/loans member gagal: %s", wList.Body.String())
	}

	// Pengembalian buku #1 oleh peminjam (stok 14 -> 15)
	loanID := int(loanData["id"].(float64))
	wRet := doRequest("PATCH", "/api/loans/"+strconv.Itoa(loanID)+"/return", "", memberToken)
	if wRet.Code != http.StatusOK {
		t.Fatalf("PATCH /api/loans/return = %d (%s), want 200", wRet.Code, wRet.Body.String())
	}
	if decode(t, wRet)["data"].(map[string]any)["status"] != "returned" {
		t.Fatalf("status setelah return bukan returned")
	}

	// Mengembalikan ulang wajib 400 Bad Request
	if wRetAgain := doRequest("PATCH", "/api/loans/"+strconv.Itoa(loanID)+"/return", "", adminToken); wRetAgain.Code != http.StatusBadRequest {
		t.Fatalf("double return = %d, want 400", wRetAgain.Code)
	}

	wBookAfterReturn := doRequest("GET", "/api/books/1", "", adminToken)
	if stock := decode(t, wBookAfterReturn)["data"].(map[string]any)["stock"].(float64); stock != 15 {
		t.Fatalf("stock after return = %v, want 15", stock)
	}
}

func TestLogoutRevokesJWTAndRoleChangeTakesEffect(t *testing.T) {
	resetData()
	memberToken := getTokenFor(t, "lyson")

	// Sebelum logout token sah
	if w := doRequest("GET", "/api/books", "", memberToken); w.Code != http.StatusOK {
		t.Fatalf("GET sebelum logout = %d, want 200", w.Code)
	}

	// Logout dengan Bearer token menaikkan token_version user
	if w := doRequest("POST", "/api/logout", "", memberToken); w.Code != http.StatusOK {
		t.Fatalf("POST /api/logout = %d, want 200", w.Code)
	}

	// Token lama dari localStorage wajib ditolak (401)
	if wAfter := doRequest("GET", "/api/books", "", memberToken); wAfter.Code != http.StatusUnauthorized {
		t.Fatalf("JWT lama setelah logout masih valid (%d), want 401", wAfter.Code)
	}

	// Perubahan role admin -> Mahasiswa di DB langsung berlaku pada request berikutnya
	adminToken := getTokenFor(t, "admin")
	adminUser, _ := testUsers.FindByUsername("admin")
	adminUser.Role = models.RoleMember
	_ = testUsers.Update(adminUser)
	if wDemoted := doRequest("POST", "/api/books", `{"title":"Demoted","author":"A","stock":1}`, adminToken); wDemoted.Code != http.StatusForbidden {
		t.Fatalf("demoted admin POST /api/books = %d, want 403", wDemoted.Code)
	}
}

func TestLoginRateLimitingAndPasswordPreservation(t *testing.T) {
	resetData()
	// Registrasi password dengan spasi tepi tidak boleh di-TrimSpace diam-diam
	wReg := doPublicAuthPost(t, "POST", "/api/register", `{"username":"spasi_user","password":" pass123 ","full_name":"Spasi"}`)
	if wReg.Code != http.StatusCreated {
		t.Fatalf("register dengan spasi gagal: %d (%s)", wReg.Code, wReg.Body.String())
	}
	if wBad := doPublicAuthPost(t, "POST", "/api/login", `{"username":"spasi_user","password":"pass123"}`); wBad.Code != http.StatusUnauthorized {
		t.Fatalf("login tanpa spasi seharusnya gagal (401), got %d", wBad.Code)
	}
	if wGood := doPublicAuthPost(t, "POST", "/api/login", `{"username":"spasi_user","password":" pass123 "}`); wGood.Code != http.StatusOK {
		t.Fatalf("login dengan spasi asli seharusnya berhasil (200), got %d", wGood.Code)
	}

	// Password > 72 byte wajib ditolak
	longPwd := strings.Repeat("a", 73)
	if wLong := doPublicAuthPost(t, "POST", "/api/register", `{"username":"longpwd","password":"`+longPwd+`"}`); wLong.Code != http.StatusBadRequest {
		t.Fatalf("password > 72 byte status = %d, want 400", wLong.Code)
	}

	// Rate limiter harus mengembalikan 429 setelah batas percobaan terlampaui
	rLimited := SetupRouter(RouterDeps{
		UserRepo:         testUsers,
		BookRepo:         testBooks,
		LoanRepo:         testLoans,
		DisableRateLimit: false,
	})
	var lastCode int
	for i := 0; i < 25; i++ {
		req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"username":"nobody_rl","password":"wrong"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "203.0.113.10:12345"
		w := httptest.NewRecorder()
		rLimited.ServeHTTP(w, req)
		lastCode = w.Code
	}
	if lastCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after 25 attempts, got %d", lastCode)
	}
}

func TestConcurrentBorrowAndDeleteActiveBookBlocked(t *testing.T) {
	resetData()
	adminToken := getTokenFor(t, "admin")

	// Set stok buku #1 tersisa 1 pcs saja
	_ = doRequest("PUT", "/api/books/1", `{"title":"Belajar Go","author":"Ayu","stock":1}`, adminToken)

	// Buat 8 user berbeda yang berlomba meminjam buku #1 secara bersamaan
	const workers = 8
	tokens := make([]string, workers)
	for i := 0; i < workers; i++ {
		uname := "reader_" + strconv.Itoa(i)
		h, _ := middleware.HashPassword("pass123")
		u := models.User{Username: uname, Password: h, FullName: uname, Role: models.RoleMember, TokenVersion: 1}
		_ = testUsers.Create(&u)
		tokens[i] = getTokenFor(t, uname)
	}

	router := SetupRouter(RouterDeps{
		UserRepo:         testUsers,
		BookRepo:         testBooks,
		LoanRepo:         testLoans,
		DisableRateLimit: true,
	})

	var wg sync.WaitGroup
	var mu sync.Mutex
	created := 0
	rejected := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(tok string) {
			defer wg.Done()
			req := httptest.NewRequest("POST", "/api/loans", strings.NewReader(`{"book_id":1}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+tok)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			mu.Lock()
			if w.Code == http.StatusCreated {
				created++
			} else if w.Code == http.StatusBadRequest {
				rejected++
			}
			mu.Unlock()
		}(tokens[i])
	}
	wg.Wait()

	if created != 1 || rejected != workers-1 {
		t.Fatalf("concurrent borrow race: created=%d rejected=%d, want 1 created & %d rejected", created, rejected, workers-1)
	}

	// Buku yang sedang dipinjam aktif tidak boleh dihapus (409 Conflict)
	if wDel := doRequest("DELETE", "/api/books/1", "", adminToken); wDel.Code != http.StatusConflict {
		t.Fatalf("delete book with active loan = %d, want 409", wDel.Code)
	}
}

func TestPaginationAndSecurityCSPHeader(t *testing.T) {
	resetData()
	token := getTestToken(t)

	wPaged := doRequest("GET", "/api/books?page=1&limit=1", "", token)
	if wPaged.Code != http.StatusOK {
		t.Fatalf("paged GET /api/books = %d, want 200", wPaged.Code)
	}
	res := decode(t, wPaged)
	if res["count"].(float64) != 1 || res["total"].(float64) != 2 {
		t.Fatalf("unexpected pagination meta: %+v", res)
	}

	wHealth := doRequest("GET", "/health", "", "")
	if csp := wHealth.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("Content-Security-Policy missing strict script-src 'self': %q", csp)
	}
}

func TestBorrowLimitMaxFiveEnforced(t *testing.T) {
	resetData()
	adminToken := getTokenFor(t, "admin")
	memberToken := getTokenFor(t, "lyson")

	// Tambah 4 buku baru sehingga total ada 6 buku tersedia
	for i := 3; i <= 6; i++ {
		w := doRequest("POST", "/api/books", `{"title":"Buku Ke-`+strconv.Itoa(i)+`","author":"Penulis","stock":5}`, adminToken)
		if w.Code != http.StatusCreated {
			t.Fatalf("gagal membuat buku %d: %d", i, w.Code)
		}
	}

	var firstLoanID int
	for bid := 1; bid <= 5; bid++ {
		w := doRequest("POST", "/api/loans", `{"book_id":`+strconv.Itoa(bid)+`}`, memberToken)
		if w.Code != http.StatusCreated {
			t.Fatalf("pinjaman #%d gagal: %d (%s)", bid, w.Code, w.Body.String())
		}
		if bid == 1 {
			firstLoanID = int(decode(t, w)["data"].(map[string]any)["id"].(float64))
		}
	}

	// Pinjaman ke-6 wajib ditolak oleh aturan batas maksimal 5 buku aktif
	if w6 := doRequest("POST", "/api/loans", `{"book_id":6}`, memberToken); w6.Code != http.StatusBadRequest {
		t.Fatalf("pinjaman ke-6 = %d, want 400 (limit 5)", w6.Code)
	}

	// Setelah 1 buku dikembalikan, pinjaman buku ke-6 diizinkan kembali
	if wRet := doRequest("PATCH", "/api/loans/"+strconv.Itoa(firstLoanID)+"/return", "", memberToken); wRet.Code != http.StatusOK {
		t.Fatalf("return gagal: %d", wRet.Code)
	}
	if w6After := doRequest("POST", "/api/loans", `{"book_id":6}`, memberToken); w6After.Code != http.StatusCreated {
		t.Fatalf("pinjaman ke-6 setelah return = %d, want 201", w6After.Code)
	}
}

func TestOverdueLoanCalculationAndFilter(t *testing.T) {
	resetData()
	memberToken := getTokenFor(t, "lyson")

	// Masukkan 1 pinjaman yang sudah melewati jatuh tempo + 1 pinjaman aktif normal
	past := time.Now().Add(-48 * time.Hour)
	_ = testLoans.Create(&models.Loan{
		BookID: 1, BookTitle: "Belajar Go", BookAuthor: "Ayu",
		UserID: 2, Username: "lyson", Borrower: "Lyson Manik",
		Status: models.LoanStatusBorrowed, BorrowedAt: past.Add(-7 * 24 * time.Hour), DueAt: past,
	})
	_ = doRequest("POST", "/api/loans", `{"book_id":2,"days":7}`, memberToken)

	wOver := doRequest("GET", "/api/loans?status=overdue", "", memberToken)
	if wOver.Code != http.StatusOK {
		t.Fatalf("GET /api/loans?status=overdue = %d, want 200", wOver.Code)
	}
	resOver := decode(t, wOver)
	if resOver["count"].(float64) != 1 {
		t.Fatalf("overdue count = %v, want 1", resOver["count"])
	}
	items := resOver["data"].([]any)
	if items[0].(map[string]any)["is_overdue"] != true {
		t.Fatalf("expected is_overdue=true on overdue loan")
	}

	wPaged := doRequest("GET", "/api/loans?page=1&limit=1", "", memberToken)
	if resP := decode(t, wPaged); resP["count"].(float64) != 1 || resP["total"].(float64) != 2 {
		t.Fatalf("unexpected loan pagination: %+v", resP)
	}
}

func TestConcurrentReturnAndStockAdjustmentHTTP(t *testing.T) {
	resetData()
	adminToken := getTokenFor(t, "admin")
	memberToken := getTokenFor(t, "lyson")

	wBorrow := doRequest("POST", "/api/loans", `{"book_id":1}`, memberToken)
	loanID := int(decode(t, wBorrow)["data"].(map[string]any)["id"].(float64))

	router := SetupRouter(RouterDeps{
		UserRepo: testUsers, BookRepo: testBooks, LoanRepo: testLoans, DisableRateLimit: true,
	})

	// 1. Concurrent Return: 5 goroutine bersamaan pada 1 loan aktif -> hanya 1 sukses 200
	startRet := make(chan struct{})
	var wgRet sync.WaitGroup
	var mu sync.Mutex
	retOK, retFail := 0, 0
	for i := 0; i < 5; i++ {
		wgRet.Add(1)
		go func() {
			defer wgRet.Done()
			<-startRet
			req := httptest.NewRequest("PATCH", "/api/loans/"+strconv.Itoa(loanID)+"/return", nil)
			req.Header.Set("Authorization", "Bearer "+memberToken)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			mu.Lock()
			if w.Code == http.StatusOK {
				retOK++
			} else if w.Code == http.StatusBadRequest {
				retFail++
			}
			mu.Unlock()
		}()
	}
	close(startRet)
	wgRet.Wait()
	if retOK != 1 || retFail != 4 {
		t.Fatalf("concurrent HTTP return: ok=%d fail=%d, want 1 & 4", retOK, retFail)
	}

	// 2. Concurrent Stock Adjustment: 6 goroutine +2 (=+12) pada stok 15 -> akhir tepat 27
	startStk := make(chan struct{})
	var wgStk sync.WaitGroup
	stkErrs := 0
	for i := 0; i < 6; i++ {
		wgStk.Add(1)
		go func() {
			defer wgStk.Done()
			<-startStk
			req := httptest.NewRequest("PATCH", "/api/books/1/stock", strings.NewReader(`{"delta":2}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+adminToken)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				mu.Lock()
				stkErrs++
				mu.Unlock()
			}
		}()
	}
	close(startStk)
	wgStk.Wait()
	if stkErrs != 0 {
		t.Fatalf("concurrent stock adjustment errors = %d", stkErrs)
	}
	wBook := doRequest("GET", "/api/books/1", "", adminToken)
	if stock := decode(t, wBook)["data"].(map[string]any)["stock"].(float64); stock != 27 {
		t.Fatalf("final stock after return (+1 -> 15) + 6*(+2) = %v, want 27", stock)
	}
}

func TestDeleteBookPolicy_WithHistoryAndPDFPreserved(t *testing.T) {
	resetData()
	adminToken := getTokenFor(t, "admin")
	memberToken := getTokenFor(t, "lyson")
	pdfDir := t.TempDir()
	router := setupRouterWithAllRepos(testUsers, testBooks, testLoans, pdfDir)

	attachTempPDF := func(bookID uint, filename string) string {
		stored := filename
		fullPath := filepath.Join(pdfDir, stored)
		if err := os.WriteFile(fullPath, []byte("%PDF-1.4\n%test\n"), 0o600); err != nil {
			t.Fatalf("gagal membuat file PDF uji: %v", err)
		}
		if _, err := testBooks.UpdatePDF(bookID, filename, 15, stored); err != nil {
			t.Fatalf("gagal attach PDF ke buku %d: %v", bookID, err)
		}
		return fullPath
	}

	pdfNoLoan := attachTempPDF(2, "no_loan.pdf")
	pdfWithHistory := attachTempPDF(1, "with_history.pdf")

	// 1. Buku tanpa riwayat peminjaman berhasil dihapus permanen dan file PDF ikut terhapus.
	reqDelFree := httptest.NewRequest("DELETE", "/api/books/2", nil)
	reqDelFree.Header.Set("Authorization", "Bearer "+adminToken)
	wDelFree := httptest.NewRecorder()
	router.ServeHTTP(wDelFree, reqDelFree)
	if wDelFree.Code != http.StatusNoContent {
		t.Fatalf("delete buku tanpa riwayat = %d, want 204 (%s)", wDelFree.Code, wDelFree.Body.String())
	}
	if _, err := os.Stat(pdfNoLoan); !os.IsNotExist(err) {
		t.Fatalf("PDF buku yang berhasil dihapus seharusnya ikut terhapus, err=%v", err)
	}

	// 2. Pinjam buku #1 (active loan) -> DELETE ditolak 409 dan PDF tetap aman.
	reqBorrow := httptest.NewRequest("POST", "/api/loans", strings.NewReader(`{"book_id":1}`))
	reqBorrow.Header.Set("Content-Type", "application/json")
	reqBorrow.Header.Set("Authorization", "Bearer "+memberToken)
	wBorrow := httptest.NewRecorder()
	router.ServeHTTP(wBorrow, reqBorrow)
	if wBorrow.Code != http.StatusCreated {
		t.Fatalf("borrow buku #1 gagal: %d (%s)", wBorrow.Code, wBorrow.Body.String())
	}
	loanID := int(decode(t, wBorrow)["data"].(map[string]any)["id"].(float64))

	reqDelActive := httptest.NewRequest("DELETE", "/api/books/1", nil)
	reqDelActive.Header.Set("Authorization", "Bearer "+adminToken)
	wDelActive := httptest.NewRecorder()
	router.ServeHTTP(wDelActive, reqDelActive)
	if wDelActive.Code != http.StatusConflict {
		t.Fatalf("delete buku dengan active loan = %d, want 409 (%s)", wDelActive.Code, wDelActive.Body.String())
	}
	if _, err := os.Stat(pdfWithHistory); err != nil {
		t.Fatalf("PDF tidak boleh terhapus saat delete ditolak (active loan): %v", err)
	}

	// 3. Kembalikan buku #1 (returned loan) -> DELETE tetap ditolak 409, histori & PDF utuh.
	reqRet := httptest.NewRequest("PATCH", "/api/loans/"+strconv.Itoa(loanID)+"/return", nil)
	reqRet.Header.Set("Authorization", "Bearer "+memberToken)
	wRet := httptest.NewRecorder()
	router.ServeHTTP(wRet, reqRet)
	if wRet.Code != http.StatusOK {
		t.Fatalf("return buku #1 gagal: %d (%s)", wRet.Code, wRet.Body.String())
	}

	reqDelReturned := httptest.NewRequest("DELETE", "/api/books/1", nil)
	reqDelReturned.Header.Set("Authorization", "Bearer "+adminToken)
	wDelReturned := httptest.NewRecorder()
	router.ServeHTTP(wDelReturned, reqDelReturned)
	if wDelReturned.Code != http.StatusConflict {
		t.Fatalf("delete buku dengan returned loan = %d, want 409 (%s)", wDelReturned.Code, wDelReturned.Body.String())
	}
	if _, err := os.Stat(pdfWithHistory); err != nil {
		t.Fatalf("PDF tidak boleh terhapus saat delete ditolak (returned loan): %v", err)
	}
	if _, err := testBooks.FindByID(1); err != nil {
		t.Fatalf("buku #1 seharusnya masih ada di database: %v", err)
	}
}

func TestCookieSecure_ReleaseDefaultAndHTTPS(t *testing.T) {
	resetData()
	t.Setenv("GIN_MODE", "release")
	t.Setenv("COOKIE_SECURE", "")

	r := setupRouterWithAllRepos(testUsers, testBooks, testLoans, t.TempDir())
	csrfTok, preCookies := fetchCSRFToken(t, r, nil)
	w := doRequestWithCSRF(t, r, "POST", "/api/login", `{"username":"lyson","password":"password123"}`, preCookies, csrfTok)
	if w.Code != http.StatusOK {
		t.Fatalf("login release mode gagal: %d (%s)", w.Code, w.Body.String())
	}

	cookies := w.Result().Cookies()
	if len(cookies) < 2 {
		t.Fatalf("expected session & auth_token cookies, got %d", len(cookies))
	}
	seen := map[string]bool{}
	for _, ck := range cookies {
		seen[ck.Name] = ck.Secure
		if !ck.Secure || !ck.HttpOnly {
			t.Fatalf("cookie %s di release harus Secure=true & HttpOnly=true, got Secure=%v HttpOnly=%v", ck.Name, ck.Secure, ck.HttpOnly)
		}
	}
	if !seen["auth_token"] || !seen["gin_books_session"] {
		t.Fatalf("cookie wajib auth_token dan gin_books_session tidak lengkap: %+v", seen)
	}
}

func parsePGDSNForCLI(dsn string) map[string]string {
	cfg := map[string]string{
		"host":    "localhost",
		"port":    "5433",
		"user":    "postgres",
		"dbname":  "gin_books_test",
		"sslmode": "disable",
	}
	trimmed := strings.TrimSpace(dsn)
	if strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://") {
		if u, err := url.Parse(trimmed); err == nil {
			if h := u.Hostname(); h != "" {
				cfg["host"] = h
			}
			if p := u.Port(); p != "" {
				cfg["port"] = p
			}
			if u.User != nil {
				if usr := u.User.Username(); usr != "" {
					cfg["user"] = usr
				}
				if pwd, ok := u.User.Password(); ok {
					cfg["password"] = pwd
				}
			}
			if db := strings.TrimPrefix(u.Path, "/"); db != "" {
				cfg["dbname"] = db
			}
			if ssl := u.Query().Get("sslmode"); ssl != "" {
				cfg["sslmode"] = ssl
			}
		}
		return cfg
	}
	for _, field := range strings.Fields(trimmed) {
		if k, v, ok := strings.Cut(field, "="); ok {
			cfg[strings.ToLower(k)] = v
		}
	}
	return cfg
}

func formatPGDSN(cfg map[string]string, dbName string) string {
	return fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%s sslmode=%s",
		cfg["host"], cfg["user"], cfg["password"], dbName, cfg["port"], cfg["sslmode"])
}

func buildEnvSlice(overrides map[string]string) []string {
	merged := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			merged[k] = v
		}
	}
	for k, v := range overrides {
		merged[k] = v
	}
	out := make([]string, 0, len(merged))
	for k, v := range merged {
		out = append(out, k+"="+v)
	}
	return out
}

func TestBootstrapAdminCLI_Postgres(t *testing.T) {
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TEST_DB_DSN tidak diset; melewati integration test binary CLI PostgreSQL")
	}
	pgCfg := parsePGDSNForCLI(dsn)
	if pgCfg["dbname"] == "gin_books_db" {
		t.Fatalf("pengujian CLI tidak boleh memakai database utama gin_books_db")
	}

	adminDB, err := gorm.Open(postgres.Open(dsn), &gorm.Config{TranslateError: true})
	if err != nil {
		t.Fatalf("gagal terhubung ke TEST_DB_DSN: %v", err)
	}
	tmpDBName := fmt.Sprintf("gin_books_cli_%d", time.Now().UnixNano())
	if err := adminDB.Exec("CREATE DATABASE " + tmpDBName).Error; err != nil {
		t.Fatalf("gagal membuat database uji terisolasi %s: %v", tmpDBName, err)
	}
	t.Cleanup(func() {
		_ = adminDB.Exec("DROP DATABASE IF EXISTS " + tmpDBName + " WITH (FORCE)").Error
		if sqlDB, err := adminDB.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	binName := "gin-books-cli-test"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(t.TempDir(), binName)
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("gagal build binary aplikasi: %v\n%s", err, string(out))
	}

	jwtSecret := "cli-test-jwt-secret-strong-32-chars-minimum"
	sessSecret := "cli-test-session-secret-strong-32-chars-min"
	validAdminPwd := "StrongCLIAdmin#2026!"

	baseEnv := map[string]string{
		"GIN_MODE":            "release",
		"JWT_SECRET":          jwtSecret,
		"SESSION_SECRET":      sessSecret,
		"DB_HOST":             pgCfg["host"],
		"DB_PORT":             pgCfg["port"],
		"DB_USER":             pgCfg["user"],
		"DB_PASSWORD":         pgCfg["password"],
		"DB_NAME":             tmpDBName,
		"DB_SSLMODE":          pgCfg["sslmode"],
		"COOKIE_SECURE":       "true",
		"ALLOWED_ORIGINS":     "https://books.example",
		"SEED_ADMIN_USERNAME": "",
		"SEED_ADMIN_PASSWORD": "",
	}

	runCLI := func(overrides map[string]string) (string, error) {
		envMap := map[string]string{}
		for k, v := range baseEnv {
			envMap[k] = v
		}
		for k, v := range overrides {
			envMap[k] = v
		}
		cmd := exec.Command(binPath, "bootstrap-admin")
		cmd.Env = buildEnvSlice(envMap)
		outBytes, err := cmd.CombinedOutput()
		out := string(outBytes)
		secretsToWatch := []string{jwtSecret, sessSecret, validAdminPwd}
		if pgCfg["password"] != "" && pgCfg["password"] != pgCfg["user"] {
			secretsToWatch = append(secretsToWatch, pgCfg["password"])
		}
		for _, secret := range secretsToWatch {
			if secret != "" && strings.Contains(out, secret) {
				t.Fatalf("output CLI membocorkan secret/password sensitif!")
			}
		}
		return out, err
	}

	// G. Bedakan kegagalan konfigurasi vs koneksi database (serta pastikan password DB tidak bocor di log)
	if out, err := runCLI(map[string]string{"JWT_SECRET": ""}); err == nil || !strings.Contains(out, "JWT_SECRET") {
		t.Fatalf("CLI tanpa JWT_SECRET di release harus gagal konfigurasi, err=%v out=%s", err, out)
	}
	uniqueBadDBPwd := "UniqFakeDBPass#991"
	if out, err := runCLI(map[string]string{"DB_NAME": "nonexistent_db_03ar1", "DB_PASSWORD": uniqueBadDBPwd, "SEED_ADMIN_USERNAME": "cli_admin", "SEED_ADMIN_PASSWORD": validAdminPwd}); err == nil || !strings.Contains(strings.ToLower(out), "database") || strings.Contains(out, uniqueBadDBPwd) {
		t.Fatalf("CLI dengan DB invalid harus gagal koneksi tanpa membocorkan password, err=%v out=%s", err, out)
	}

	// B. Tanpa credential & partial credential pada DB kosong -> ditolak & 0 akun dibuat
	for _, tc := range []struct {
		name string
		env  map[string]string
	}{
		{"empty_both", map[string]string{"SEED_ADMIN_USERNAME": "", "SEED_ADMIN_PASSWORD": ""}},
		{"missing_username", map[string]string{"SEED_ADMIN_USERNAME": "", "SEED_ADMIN_PASSWORD": validAdminPwd}},
		{"missing_password", map[string]string{"SEED_ADMIN_USERNAME": "cli_admin", "SEED_ADMIN_PASSWORD": ""}},
	} {
		if out, err := runCLI(tc.env); err == nil {
			t.Fatalf("CLI (%s) seharusnya ditolak, out=%s", tc.name, out)
		}
	}

	// C. Password invalid (lemah, placeholder, terlalu pendek, >72 byte) -> ditolak
	for _, badPwd := range []string{
		"admin123",
		"password123",
		"ganti-dengan-password-admin-kuat",
		"short11char",
		strings.Repeat("x", 73),
	} {
		if out, err := runCLI(map[string]string{"SEED_ADMIN_USERNAME": "cli_admin", "SEED_ADMIN_PASSWORD": badPwd}); err == nil {
			t.Fatalf("CLI seharusnya menolak password invalid %q, out=%s", badPwd, out)
		}
	}

	cliDB, err := gorm.Open(postgres.Open(formatPGDSN(pgCfg, tmpDBName)), &gorm.Config{TranslateError: true})
	if err != nil {
		t.Fatalf("gagal membuka koneksi verifikasi ke %s: %v", tmpDBName, err)
	}
	defer func() {
		if sqlDB, err := cliDB.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}()

	var preUserCount int64
	cliDB.Model(&models.User{}).Count(&preUserCount)
	if preUserCount != 0 {
		t.Fatalf("user tidak boleh tercipta saat validasi CLI gagal, got %d", preUserCount)
	}

	// A. Eksekusi CLI bootstrap-admin pada DB kosong dengan credential valid -> exit code 0!
	outA, errA := runCLI(map[string]string{"SEED_ADMIN_USERNAME": "cli_admin", "SEED_ADMIN_PASSWORD": validAdminPwd})
	if errA != nil {
		t.Fatalf("bootstrap-admin pada DB kosong seharusnya exit code 0, err=%v out=%s", errA, outA)
	}

	var usersAfterA []models.User
	if err := cliDB.Order("id asc").Find(&usersAfterA).Error; err != nil {
		t.Fatalf("gagal query users pasca bootstrap A: %v", err)
	}
	if len(usersAfterA) != 1 {
		t.Fatalf("expected 1 admin user after first bootstrap, got %d", len(usersAfterA))
	}
	adminUser := usersAfterA[0]
	if adminUser.Username != "cli_admin" || adminUser.Role != models.RoleAdmin {
		t.Fatalf("unexpected admin user: %+v", adminUser)
	}
	if adminUser.Password == validAdminPwd || !strings.HasPrefix(adminUser.Password, "$2") || !middleware.CheckPasswordHash(validAdminPwd, adminUser.Password) {
		t.Fatalf("password admin harus tersimpan dalam Bcrypt hash yang valid")
	}
	var bookCount int64
	cliDB.Model(&models.Book{}).Count(&bookCount)
	if bookCount != 0 {
		t.Fatalf("jalur CLI bootstrap-admin tidak boleh men-seed buku default, got %d", bookCount)
	}

	// Verifikasi schema constraints tetap terbuat via RunSchemaMigrations
	var chkCount int64
	cliDB.Raw(`SELECT COUNT(*) FROM pg_constraint WHERE conrelid = 'loans'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) ILIKE '%status%'`).Scan(&chkCount)
	if chkCount != 1 {
		t.Fatalf("expected chk_loans_status created by bootstrap schema migration, got %d", chkCount)
	}

	// E. Restart / jalankan ulang bootstrap-admin dengan username sama -> exit non-zero, tidak duplikat & hash tidak berubah
	if outDup, errDup := runCLI(map[string]string{"SEED_ADMIN_USERNAME": "cli_admin", "SEED_ADMIN_PASSWORD": "AnotherStrongPassword#2026"}); errDup == nil {
		t.Fatalf("bootstrap ulang username sama seharusnya gagal, out=%s", outDup)
	}
	var afterDup models.User
	cliDB.Where("username = ?", "cli_admin").First(&afterDup)
	if afterDup.Password != adminUser.Password {
		t.Fatalf("hash password admin existing berubah saat bootstrap ulang")
	}

	// D & F. Akun existing (non-admin Member) tidak boleh ditimpa atau dinaikkan role-nya
	memPwdHash, _ := middleware.HashPassword("MemberPassword#2026")
	existingMember := models.User{
		Username:     "existing_member",
		Password:     memPwdHash,
		FullName:     "Existing Member",
		Role:         models.RoleUser,
		TokenVersion: 1,
	}
	if err := cliDB.Create(&existingMember).Error; err != nil {
		t.Fatalf("gagal membuat existing_member uji: %v", err)
	}
	if outMem, errMem := runCLI(map[string]string{"SEED_ADMIN_USERNAME": "existing_member", "SEED_ADMIN_PASSWORD": validAdminPwd}); errMem == nil {
		t.Fatalf("bootstrap pada username existing_member seharusnya ditolak, out=%s", outMem)
	}
	var checkedMember models.User
	cliDB.Where("username = ?", "existing_member").First(&checkedMember)
	if checkedMember.Role != models.RoleUser || checkedMember.Password != memPwdHash {
		t.Fatalf("akun existing_member berubah: role=%s", checkedMember.Role)
	}

	// G2. Normal server startup dengan SEED_ADMIN_* masih di env -> sehat (/health 200) tanpa duplikasi
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("gagal alokasi port ephemeral: %v", err)
	}
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()

	srvEnv := map[string]string{}
	for k, v := range baseEnv {
		srvEnv[k] = v
	}
	srvEnv["PORT"] = port
	srvEnv["SEED_ADMIN_USERNAME"] = "cli_admin"
	srvEnv["SEED_ADMIN_PASSWORD"] = validAdminPwd

	srvCmd := exec.Command(binPath)
	srvCmd.Env = buildEnvSlice(srvEnv)
	if err := srvCmd.Start(); err != nil {
		t.Fatalf("gagal menjalankan server release normal: %v", err)
	}
	t.Cleanup(func() {
		if srvCmd.Process != nil {
			_ = srvCmd.Process.Kill()
			_, _ = srvCmd.Process.Wait()
		}
	})

	healthURL := "http://127.0.0.1:" + port + "/health"
	var healthy bool
	client := &http.Client{Timeout: time.Second}
	for i := 0; i < 20; i++ {
		resp, err := client.Get(healthURL)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				healthy = true
				break
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !healthy {
		t.Fatalf("normal server startup gagal merespons /health 200")
	}

	var finalUsers int64
	cliDB.Model(&models.User{}).Count(&finalUsers)
	if finalUsers != 2 {
		t.Fatalf("expected exactly 2 users (cli_admin + existing_member) after normal startup, got %d", finalUsers)
	}
}

func TestCSRFTokenEndpoint_GenerationConsistencyAndNoStore(t *testing.T) {
	resetData()
	r := setupRouterWithAllRepos(testUsers, testBooks, testLoans, t.TempDir())

	// 1. Session A mendapat token >= 32 byte Base64 URL-safe + Cache-Control: no-store
	req1 := httptest.NewRequest("GET", "/api/csrf", nil)
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req1)
	if w1.Code != http.StatusOK {
		t.Fatalf("GET /api/csrf = %d, want 200", w1.Code)
	}
	if cc := w1.Header().Get("Cache-Control"); !strings.Contains(strings.ToLower(cc), "no-store") {
		t.Fatalf("GET /api/csrf Cache-Control = %q, want no-store", cc)
	}
	tok1 := decode(t, w1)["csrf_token"].(string)
	if len(tok1) < 43 {
		t.Fatalf("CSRF token entropy terlalu pendek: len=%d", len(tok1))
	}
	cookies1 := w1.Result().Cookies()

	// 2. Request berikutnya pada session yang sama mengembalikan token identik
	tok1Again, _ := fetchCSRFToken(t, r, cookies1)
	if tok1Again != tok1 {
		t.Fatalf("token CSRF berubah pada session yang sama: %q != %q", tok1Again, tok1)
	}

	// 3. Session B berbeda mendapat token berbeda
	tok2, _ := fetchCSRFToken(t, r, nil)
	if tok2 == tok1 {
		t.Fatalf("session berbeda seharusnya memperoleh token CSRF berbeda")
	}

	// 4. Cross-site / origin asing pada GET /api/csrf ditolak 403 tanpa membocorkan token
	for _, hdrs := range []map[string]string{
		{"Origin": "https://evil.example"},
		{"Sec-Fetch-Site": "cross-site"},
	} {
		reqBad := httptest.NewRequest("GET", "/api/csrf", nil)
		for k, v := range hdrs {
			reqBad.Header.Set(k, v)
		}
		wBad := httptest.NewRecorder()
		r.ServeHTTP(wBad, reqBad)
		if wBad.Code != http.StatusForbidden {
			t.Fatalf("GET /api/csrf dengan %v = %d, want 403", hdrs, wBad.Code)
		}
		if strings.Contains(wBad.Body.String(), "csrf_token") {
			t.Fatalf("GET /api/csrf tidak boleh membocorkan token ke origin tidak sah")
		}
	}
}

func TestCSRFProtection_ValidationLoginRegisterAndRotation(t *testing.T) {
	resetData()
	r := setupRouterWithAllRepos(testUsers, testBooks, testLoans, t.TempDir())

	// 1. Pre-auth login & register tanpa CSRF token wajib ditolak 403
	if w := doRequestWithCSRF(t, r, "POST", "/api/login", `{"username":"admin","password":"admin123"}`, nil, ""); w.Code != http.StatusForbidden {
		t.Fatalf("POST /api/login tanpa CSRF = %d, want 403", w.Code)
	}
	if w := doRequestWithCSRF(t, r, "POST", "/api/register", `{"username":"csrf_new","password":"password123"}`, nil, ""); w.Code != http.StatusForbidden {
		t.Fatalf("POST /api/register tanpa CSRF = %d, want 403", w.Code)
	}

	// 2. Register + Login dengan pre-auth CSRF token valid berhasil, lalu CSRF dirotasi
	preCSRF, preCookies := fetchCSRFToken(t, r, nil)
	wReg := doRequestWithCSRF(t, r, "POST", "/api/register", `{"username":"csrf_member","password":"password123","full_name":"CSRF Member"}`, preCookies, preCSRF)
	if wReg.Code != http.StatusCreated {
		t.Fatalf("POST /api/register dengan CSRF valid = %d (%s), want 201", wReg.Code, wReg.Body.String())
	}

	wLogin := doRequestWithCSRF(t, r, "POST", "/api/login", `{"username":"admin","password":"admin123"}`, preCookies, preCSRF)
	if wLogin.Code != http.StatusOK {
		t.Fatalf("POST /api/login dengan CSRF valid = %d (%s), want 200", wLogin.Code, wLogin.Body.String())
	}
	authCookies := mergeTestCookies(preCookies, wLogin.Result().Cookies())

	// 3. Token pre-auth lama tidak dapat dipakai ulang setelah login (rotasi token)
	if wStale := doRequestWithCSRF(t, r, "POST", "/api/books", `{"title":"Stale","author":"A","stock":1}`, authCookies, preCSRF); wStale.Code != http.StatusForbidden {
		t.Fatalf("token pre-auth setelah rotasi login masih diterima (%d), want 403", wStale.Code)
	}

	// 4. Token CSRF baru pasca login berhasil untuk mutasi, sementara missing/empty/wrong/other-session ditolak 403
	postCSRF, authCookies := fetchCSRFToken(t, r, authCookies)
	if postCSRF == preCSRF {
		t.Fatalf("CSRF token wajib dirotasi saat login")
	}
	otherCSRF, _ := fetchCSRFToken(t, r, nil)
	for _, badTok := range []string{"", "   ", "wrong-csrf-token", otherCSRF} {
		wBad := doRequestWithCSRF(t, r, "POST", "/api/books", `{"title":"BadCSRF","author":"A","stock":1}`, authCookies, badTok)
		if wBad.Code != http.StatusForbidden {
			t.Fatalf("mutasi cookie auth dengan token %q = %d, want 403", badTok, wBad.Code)
		}
		if strings.Contains(wBad.Body.String(), postCSRF) {
			t.Fatalf("error CSRF tidak boleh membocorkan session CSRF token")
		}
	}

	// Valid full cookie-auth + CSRF flow: create book, update, stock, bookmark, borrow, return, profile, delete
	wCreate := doRequestWithCSRF(t, r, "POST", "/api/books", `{"title":"CSRF Safe Book","author":"Author","stock":3}`, authCookies, postCSRF)
	if wCreate.Code != http.StatusCreated {
		t.Fatalf("POST /api/books dengan CSRF valid = %d (%s)", wCreate.Code, wCreate.Body.String())
	}
	newID := int(decode(t, wCreate)["data"].(map[string]any)["id"].(float64))
	if wUpd := doRequestWithCSRF(t, r, "PUT", "/api/books/"+strconv.Itoa(newID), `{"title":"CSRF Safe Book v2","author":"Author","stock":3}`, authCookies, postCSRF); wUpd.Code != http.StatusOK {
		t.Fatalf("PUT /api/books dengan CSRF valid = %d", wUpd.Code)
	}
	if wStk := doRequestWithCSRF(t, r, "PATCH", "/api/books/"+strconv.Itoa(newID)+"/stock", `{"delta":2}`, authCookies, postCSRF); wStk.Code != http.StatusOK {
		t.Fatalf("PATCH /stock dengan CSRF valid = %d", wStk.Code)
	}
	if wBm := doRequestWithCSRF(t, r, "PATCH", "/api/books/"+strconv.Itoa(newID)+"/bookmark", "", authCookies, postCSRF); wBm.Code != http.StatusOK {
		t.Fatalf("PATCH /bookmark dengan CSRF valid = %d", wBm.Code)
	}
	if wProf := doRequestWithCSRF(t, r, "PUT", "/api/me/profile", `{"full_name":"Admin CSRF"}`, authCookies, postCSRF); wProf.Code != http.StatusOK {
		t.Fatalf("PUT /api/me/profile dengan CSRF valid = %d", wProf.Code)
	}
	wBorrow := doRequestWithCSRF(t, r, "POST", "/api/loans", `{"book_id":1,"days":7}`, authCookies, postCSRF)
	if wBorrow.Code != http.StatusCreated {
		t.Fatalf("POST /api/loans dengan CSRF valid = %d", wBorrow.Code)
	}
	loanID := int(decode(t, wBorrow)["data"].(map[string]any)["id"].(float64))
	if wRet := doRequestWithCSRF(t, r, "PATCH", "/api/loans/"+strconv.Itoa(loanID)+"/return", "", authCookies, postCSRF); wRet.Code != http.StatusOK {
		t.Fatalf("PATCH /return dengan CSRF valid = %d", wRet.Code)
	}
	if wDel := doRequestWithCSRF(t, r, "DELETE", "/api/books/"+strconv.Itoa(newID), "", authCookies, postCSRF); wDel.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/books dengan CSRF valid = %d", wDel.Code)
	}
}

func TestCSRFProtection_TransportCompatibility(t *testing.T) {
	resetData()
	r := setupRouterWithAllRepos(testUsers, testBooks, testLoans, t.TempDir())

	preCSRF, preCookies := fetchCSRFToken(t, r, nil)
	wLogin := doRequestWithCSRF(t, r, "POST", "/api/login", `{"username":"admin","password":"admin123"}`, preCookies, preCSRF)
	if wLogin.Code != http.StatusOK {
		t.Fatalf("login gagal: %d", wLogin.Code)
	}
	jwtTok := decode(t, wLogin)["token"].(string)
	authCookies := mergeTestCookies(preCookies, wLogin.Result().Cookies())

	// 1. Cookie + Bearer TANPA X-CSRF-Token wajib tetap ditolak 403 (anti-bypass)
	reqBoth := httptest.NewRequest("POST", "/api/books", strings.NewReader(`{"title":"Bypass","author":"A","stock":1}`))
	reqBoth.Header.Set("Content-Type", "application/json")
	reqBoth.Header.Set("Authorization", "Bearer "+jwtTok)
	for _, ck := range authCookies {
		reqBoth.AddCookie(ck)
	}
	wBoth := httptest.NewRecorder()
	r.ServeHTTP(wBoth, reqBoth)
	if wBoth.Code != http.StatusForbidden {
		t.Fatalf("cookie + Bearer tanpa X-CSRF-Token = %d, want 403", wBoth.Code)
	}

	// 2. Bearer-only TANPA cookie (klien API non-browser, tanpa Origin) tetap diizinkan
	reqBearer := httptest.NewRequest("POST", "/api/books", strings.NewReader(`{"title":"BearerAPI","author":"A","stock":2}`))
	reqBearer.Header.Set("Content-Type", "application/json")
	reqBearer.Header.Set("Authorization", "Bearer "+jwtTok)
	wBearer := httptest.NewRecorder()
	r.ServeHTTP(wBearer, reqBearer)
	if wBearer.Code != http.StatusCreated {
		t.Fatalf("Bearer-only tanpa cookie seharusnya 201 Created, got %d (%s)", wBearer.Code, wBearer.Body.String())
	}

	// 3. Request tanpa autentikasi apa pun tetap mendapat 401 Unauthorized (bukan 403 CSRF)
	reqUnauth := httptest.NewRequest("POST", "/api/books", strings.NewReader(`{"title":"NoAuth","author":"A","stock":1}`))
	reqUnauth.Header.Set("Content-Type", "application/json")
	wUnauth := httptest.NewRecorder()
	r.ServeHTTP(wUnauth, reqUnauth)
	if wUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated POST /api/books = %d, want 401", wUnauth.Code)
	}
}

func TestCSRFProtection_OriginFetchMetadataAndUntrustedProxy(t *testing.T) {
	resetData()
	t.Setenv("ALLOWED_ORIGINS", "https://trusted.example")
	t.Setenv("TRUSTED_PROXIES", "")
	r := setupRouterWithAllRepos(testUsers, testBooks, testLoans, t.TempDir())

	preCSRF, preCookies := fetchCSRFToken(t, r, nil)
	wLogin := doRequestWithCSRF(t, r, "POST", "/api/login", `{"username":"admin","password":"admin123"}`, preCookies, preCSRF)
	authCookies := mergeTestCookies(preCookies, wLogin.Result().Cookies())
	csrfTok, authCookies := fetchCSRFToken(t, r, authCookies)

	cases := []struct {
		name       string
		headers    map[string]string
		remoteAddr string
		wantCode   int
	}{
		{"same_origin_ok", map[string]string{"Origin": "http://example.com", "Sec-Fetch-Site": "same-origin"}, "198.51.100.10:1234", http.StatusCreated},
		{"explicit_allowed_origin_ok", map[string]string{"Origin": "https://trusted.example"}, "198.51.100.10:1234", http.StatusCreated},
		{"foreign_origin_blocked", map[string]string{"Origin": "https://evil.example"}, "198.51.100.10:1234", http.StatusForbidden},
		{"sibling_subdomain_blocked", map[string]string{"Origin": "http://sub.example.com", "Sec-Fetch-Site": "same-site"}, "198.51.100.10:1234", http.StatusForbidden},
		{"cross_site_fetch_metadata_blocked", map[string]string{"Origin": "http://example.com", "Sec-Fetch-Site": "cross-site"}, "198.51.100.10:1234", http.StatusForbidden},
		{"same_site_without_origin_blocked", map[string]string{"Sec-Fetch-Site": "same-site"}, "198.51.100.10:1234", http.StatusForbidden},
		{"foreign_referer_fallback_blocked", map[string]string{"Referer": "https://evil.example/attack.html"}, "198.51.100.10:1234", http.StatusForbidden},
		// Spoofed X-Forwarded-Proto/Host dari IP tidak tepercaya tidak boleh membuat https://evil-proxy.example dianggap same-origin
		{"spoofed_forwarded_headers_blocked", map[string]string{"Origin": "https://spoofed.example", "X-Forwarded-Proto": "https", "X-Forwarded-Host": "spoofed.example"}, "198.51.100.99:9999", http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/api/books", strings.NewReader(`{"title":"OriginCheck","author":"A","stock":1}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set(middleware.CSRFHeaderName, csrfTok)
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			for _, ck := range authCookies {
				req.AddCookie(ck)
			}
			if tc.remoteAddr != "" {
				req.RemoteAddr = tc.remoteAddr
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.wantCode {
				t.Fatalf("%s: got status %d, want %d (body: %s)", tc.name, w.Code, tc.wantCode, w.Body.String())
			}
		})
	}
}

func TestLogoutSecurity_GetRemovedAndFullCleanup(t *testing.T) {
	resetData()
	r := setupRouterWithAllRepos(testUsers, testBooks, testLoans, t.TempDir())

	preCSRF, preCookies := fetchCSRFToken(t, r, nil)
	wLogin := doRequestWithCSRF(t, r, "POST", "/api/login", `{"username":"lyson","password":"password123"}`, preCookies, preCSRF)
	if wLogin.Code != http.StatusOK {
		t.Fatalf("login gagal: %d", wLogin.Code)
	}
	jwtTok := decode(t, wLogin)["token"].(string)
	authCookies := mergeTestCookies(preCookies, wLogin.Result().Cookies())
	csrfTok, authCookies := fetchCSRFToken(t, r, authCookies)

	// 1. GET /api/logout sudah dihapus (404) & tidak mencabut session/TokenVersion
	reqGetLogout := httptest.NewRequest("GET", "/api/logout", nil)
	for _, ck := range authCookies {
		reqGetLogout.AddCookie(ck)
	}
	wGetLogout := httptest.NewRecorder()
	r.ServeHTTP(wGetLogout, reqGetLogout)
	if wGetLogout.Code != http.StatusNotFound && wGetLogout.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/logout = %d, want 404/405", wGetLogout.Code)
	}
	if wCheck := doRequestWithCookies(r, "GET", "/api/books", "", authCookies); wCheck.Code != http.StatusOK {
		t.Fatalf("GET /api/logout tidak boleh mengubah state sesi, GET /api/books = %d", wCheck.Code)
	}

	// 2. POST /api/logout dengan cookie tanpa CSRF ditolak 403
	if wNoCSRF := doRequestWithCSRF(t, r, "POST", "/api/logout", "", authCookies, ""); wNoCSRF.Code != http.StatusForbidden {
		t.Fatalf("POST /api/logout tanpa CSRF = %d, want 403", wNoCSRF.Code)
	}

	// 3. POST /api/logout dengan CSRF valid berhasil, membersihkan kedua cookie (MaxAge <= 0, HttpOnly, SameSite=Lax), dan mencabut JWT/CSRF
	wLogout := doRequestWithCSRF(t, r, "POST", "/api/logout", "", authCookies, csrfTok)
	if wLogout.Code != http.StatusOK {
		t.Fatalf("POST /api/logout = %d, want 200 (%s)", wLogout.Code, wLogout.Body.String())
	}

	cleared := map[string]*http.Cookie{}
	for _, ck := range wLogout.Result().Cookies() {
		cleared[ck.Name] = ck
	}
	for _, cname := range []string{"gin_books_session", "auth_token"} {
		ck, ok := cleared[cname]
		if !ok {
			t.Fatalf("logout harus mengirim Set-Cookie penghapusan untuk %s", cname)
		}
		if ck.MaxAge > 0 || !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/" {
			t.Fatalf("cookie cleanup %s tidak sesuai: MaxAge=%d HttpOnly=%v SameSite=%v Path=%q", cname, ck.MaxAge, ck.HttpOnly, ck.SameSite, ck.Path)
		}
	}

	// Token JWT lama & cookie lama tidak lagi berlaku
	if wOldJWT := doRequest("GET", "/api/books", "", jwtTok); wOldJWT.Code != http.StatusUnauthorized {
		t.Fatalf("JWT lama setelah logout = %d, want 401", wOldJWT.Code)
	}
	if wOldCookie := doRequestWithCookies(r, "GET", "/api/books", "", authCookies); wOldCookie.Code != http.StatusUnauthorized {
		t.Fatalf("cookie lama setelah logout = %d, want 401", wOldCookie.Code)
	}
}

func cookieByName(cookies []*http.Cookie, name string) *http.Cookie {
	for _, ck := range cookies {
		if ck.Name == name {
			return ck
		}
	}
	return nil
}

func TestSSRAuthentication_RevocationDeletionCleanupAndNoRedirectLoop(t *testing.T) {
	resetData()
	r := setupRouterWithRepos(testUsers, testBooks)

	// 1. Pre-auth /login dengan session CSRF tidak boleh menghapus cookie CSRF
	preCSRF, preCookies := fetchCSRFToken(t, r, nil)
	wLoginAnon := doRequestWithCookies(r, "GET", "/login", "", preCookies)
	if wLoginAnon.Code != http.StatusOK {
		t.Fatalf("GET /login anonymous = %d, want 200", wLoginAnon.Code)
	}
	if cleared := cookieByName(wLoginAnon.Result().Cookies(), "gin_books_session"); cleared != nil && cleared.MaxAge < 0 {
		t.Fatalf("GET /login tidak boleh menghapus session CSRF pre-auth")
	}

	// Login sebagai lyson untuk memperoleh session + auth_token + JWT
	wLogin := doRequestWithCSRF(t, r, "POST", "/api/login", `{"username":"lyson","password":"password123"}`, preCookies, preCSRF)
	if wLogin.Code != http.StatusOK {
		t.Fatalf("login gagal = %d (%s)", wLogin.Code, wLogin.Body.String())
	}
	loginJSON := decode(t, wLogin)
	jwtTok, _ := loginJSON["token"].(string)
	authCookies := mergeTestCookies(preCookies, wLogin.Result().Cookies())
	sessionCookie := cookieByName(authCookies, "gin_books_session")
	authCookie := cookieByName(authCookies, "auth_token")
	if sessionCookie == nil || authCookie == nil {
		t.Fatalf("login harus menyetel gin_books_session dan auth_token")
	}

	// 2. Session valid & JWT cookie valid -> /login redirect ke /, sedangkan / dan /books -> 200
	if w := doRequestWithCookies(r, "GET", "/login", "", []*http.Cookie{sessionCookie}); w.Code != http.StatusFound || w.Header().Get("Location") != "/" {
		t.Fatalf("GET /login session valid = (%d, %q), want (302, /)", w.Code, w.Header().Get("Location"))
	}
	if w := doRequestWithCookies(r, "GET", "/login", "", []*http.Cookie{authCookie}); w.Code != http.StatusFound || w.Header().Get("Location") != "/" {
		t.Fatalf("GET /login auth_token valid = (%d, %q), want (302, /)", w.Code, w.Header().Get("Location"))
	}
	if w := doRequestWithCookies(r, "GET", "/", "", authCookies); w.Code != http.StatusOK {
		t.Fatalf("GET / valid = %d, want 200", w.Code)
	}
	if w := doRequestWithCookies(r, "GET", "/books", "", []*http.Cookie{authCookie}); w.Code != http.StatusOK {
		t.Fatalf("GET /books auth_token valid = %d, want 200", w.Code)
	}

	// 3. JWT expired / invalid signature / alg=none pada SSR /books ditolak (302 -> /login) + auth_token dibersihkan
	expiredTok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.JWTClaims{
		UserID: 2, Username: "lyson", Role: models.RoleMember, TokenVersion: 1,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour))},
	}).SignedString([]byte("any-key"))
	noneTok, _ := jwt.NewWithClaims(jwt.SigningMethodNone, middleware.JWTClaims{
		UserID: 2, Username: "lyson", Role: models.RoleMember, TokenVersion: 1,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)

	for name, badTok := range map[string]string{
		"expired_or_badsig": expiredTok,
		"alg_none":          noneTok,
	} {
		wBad := doRequestWithCookies(r, "GET", "/books", "", []*http.Cookie{{Name: "auth_token", Value: badTok}})
		if wBad.Code != http.StatusFound || wBad.Header().Get("Location") != "/login" {
			t.Fatalf("%s SSR /books = (%d, %q), want (302, /login)", name, wBad.Code, wBad.Header().Get("Location"))
		}
		if cleared := cookieByName(wBad.Result().Cookies(), "auth_token"); cleared == nil || cleared.MaxAge >= 0 {
			t.Fatalf("%s SSR /books harus membersihkan auth_token cookie, got %+v", name, cleared)
		}
	}

	// 4. Logout via Bearer menaikkan TokenVersion -> cookie lama di browser menjadi REVOKED
	if wOut := doRequest("POST", "/api/logout", "", jwtTok); wOut.Code != http.StatusOK {
		t.Fatalf("Bearer POST /api/logout = %d, want 200", wOut.Code)
	}

	// SSR GET / dan GET /books dengan cookie revoked wajib redirect ke /login dan membersihkan kedua cookie (tanpa redirect loop!)
	wRootRevoked := doRequestWithCookies(r, "GET", "/", "", authCookies)
	if wRootRevoked.Code != http.StatusFound || wRootRevoked.Header().Get("Location") != "/login" {
		t.Fatalf("GET / dengan session revoked = (%d, %q), want (302, /login)", wRootRevoked.Code, wRootRevoked.Header().Get("Location"))
	}
	if cs := cookieByName(wRootRevoked.Result().Cookies(), "gin_books_session"); cs == nil || cs.MaxAge >= 0 {
		t.Fatalf("GET / revoked harus menghapus gin_books_session, got %+v", cs)
	}
	if ca := cookieByName(wRootRevoked.Result().Cookies(), "auth_token"); ca == nil || ca.MaxAge >= 0 {
		t.Fatalf("GET / revoked harus menghapus auth_token, got %+v", ca)
	}

	// Mengikuti redirect ke /login dengan cookie revoked tidak boleh memantul kembali ke /
	wLoginRevoked := doRequestWithCookies(r, "GET", "/login", "", authCookies)
	if wLoginRevoked.Code != http.StatusOK {
		t.Fatalf("GET /login dengan session revoked = (%d, Location=%q), want 200 tanpa redirect loop", wLoginRevoked.Code, wLoginRevoked.Header().Get("Location"))
	}
	if cs := cookieByName(wLoginRevoked.Result().Cookies(), "gin_books_session"); cs == nil || cs.MaxAge >= 0 {
		t.Fatalf("GET /login revoked harus menghapus gin_books_session")
	}
	if ca := cookieByName(wLoginRevoked.Result().Cookies(), "auth_token"); ca == nil || ca.MaxAge >= 0 {
		t.Fatalf("GET /login revoked harus menghapus auth_token")
	}

	// 5. Jika cookie session valid tetap ada dan header Authorization Bearer yang tidak dipakai SSR invalid/berbeda, cookie valid tidak dihapus
	wLogin2 := doRequestWithCSRF(t, r, "POST", "/api/login", `{"username":"lyson","password":"password123"}`, preCookies, preCSRF)
	freshCookies := mergeTestCookies(preCookies, wLogin2.Result().Cookies())
	reqKeep := httptest.NewRequest("GET", "/books", nil)
	for _, ck := range freshCookies {
		reqKeep.AddCookie(ck)
	}
	reqKeep.Header.Set("Authorization", "Bearer invalid.unused.token")
	wKeep := httptest.NewRecorder()
	r.ServeHTTP(wKeep, reqKeep)
	if wKeep.Code != http.StatusOK {
		t.Fatalf("GET /books dengan session valid = %d, want 200", wKeep.Code)
	}
	if cleared := cookieByName(wKeep.Result().Cookies(), "gin_books_session"); cleared != nil && cleared.MaxAge < 0 {
		t.Fatalf("session valid tidak boleh dihapus saat Bearer tidak digunakan")
	}
}

func TestIdentityValidation_EndToEndUserIDAndDeletion(t *testing.T) {
	resetData()
	r := setupRouterWithRepos(testUsers, testBooks)

	// 1. JWT dengan UserID tidak cocok dengan DB ditolak 401 baik di API maupun SSR
	mismatchedTok, err := middleware.GenerateToken(models.User{
		ID: 999, Username: "lyson", FullName: "Lyson Manik", Role: models.RoleMember, TokenVersion: 1,
	})
	if err != nil {
		t.Fatalf("gagal generate token: %v", err)
	}
	if wAPI := doRequest("GET", "/api/me", "", mismatchedTok); wAPI.Code != http.StatusUnauthorized {
		t.Fatalf("API UserID mismatch = %d, want 401", wAPI.Code)
	}
	if wSSR := doRequestWithCookies(r, "GET", "/books", "", []*http.Cookie{{Name: "auth_token", Value: mismatchedTok}}); wSSR.Code != http.StatusFound || wSSR.Header().Get("Location") != "/login" {
		t.Fatalf("SSR UserID mismatch = (%d, %q), want (302, /login)", wSSR.Code, wSSR.Header().Get("Location"))
	}

	// 2. Hapus user dari DB lalu daftarkan kembali username sama dengan ID baru -> token lama ditolak API & SSR
	lysonTok := getTokenFor(t, "lyson")
	testUsers.mu.Lock()
	filtered := make([]models.User, 0, len(testUsers.users))
	for _, u := range testUsers.users {
		if u.Username != "lyson" {
			filtered = append(filtered, u)
		}
	}
	testUsers.users = filtered
	testUsers.mu.Unlock()

	if wDelAPI := doRequest("GET", "/api/me", "", lysonTok); wDelAPI.Code != http.StatusUnauthorized {
		t.Fatalf("API setelah user dihapus = %d, want 401", wDelAPI.Code)
	}
	if wDelSSR := doRequestWithCookies(r, "GET", "/books", "", []*http.Cookie{{Name: "auth_token", Value: lysonTok}}); wDelSSR.Code != http.StatusFound || wDelSSR.Header().Get("Location") != "/login" {
		t.Fatalf("SSR setelah user dihapus = (%d, %q), want (302, /login)", wDelSSR.Code, wDelSSR.Header().Get("Location"))
	}

	// Daftarkan ulang username "lyson" dengan ID baru (nextID >= 3) dan TokenVersion=1
	_ = testUsers.Create(&models.User{Username: "lyson", Password: "x", FullName: "Lyson Baru", Role: models.RoleMember, TokenVersion: 1})
	if wRecreated := doRequest("GET", "/api/me", "", lysonTok); wRecreated.Code != http.StatusUnauthorized {
		t.Fatalf("token user lama dengan username sama ID berbeda = %d, want 401", wRecreated.Code)
	}
}

func TestTransportPriority_CookieVsBearerConflicts(t *testing.T) {
	resetData()
	r := setupRouterWithRepos(testUsers, testBooks)

	preCSRF, preCookies := fetchCSRFToken(t, r, nil)
	wLogin := doRequestWithCSRF(t, r, "POST", "/api/login", `{"username":"admin","password":"admin123"}`, preCookies, preCSRF)
	if wLogin.Code != http.StatusOK {
		t.Fatalf("login admin gagal: %d", wLogin.Code)
	}
	adminCookies := mergeTestCookies(preCookies, wLogin.Result().Cookies())
	lysonBearer := getTokenFor(t, "lyson")
	adminBearer := getTokenFor(t, "admin")

	// 1. Cookie valid (admin) + Bearer user berbeda (lyson) -> mengikuti prioritas session/cookie (identitas admin)
	reqConflict := httptest.NewRequest("GET", "/api/me", nil)
	for _, ck := range adminCookies {
		reqConflict.AddCookie(ck)
	}
	reqConflict.Header.Set("Authorization", "Bearer "+lysonBearer)
	wConflict := httptest.NewRecorder()
	r.ServeHTTP(wConflict, reqConflict)
	if wConflict.Code != http.StatusOK {
		t.Fatalf("Cookie(admin)+Bearer(lyson) GET /api/me = %d, want 200", wConflict.Code)
	}
	meData := decode(t, wConflict)["data"].(map[string]any)
	if meData["username"] != "admin" {
		t.Fatalf("prioritas transport harus memilih session/cookie (admin), got %v", meData["username"])
	}

	// 2. Cookie auth_token invalid + Bearer valid (admin) -> ditolak 401 (tanpa silent fallback)
	reqBadCookie := httptest.NewRequest("GET", "/api/me", nil)
	reqBadCookie.AddCookie(&http.Cookie{Name: "auth_token", Value: "invalid.cookie.jwt"})
	reqBadCookie.Header.Set("Authorization", "Bearer "+adminBearer)
	wBadCookie := httptest.NewRecorder()
	r.ServeHTTP(wBadCookie, reqBadCookie)
	if wBadCookie.Code != http.StatusUnauthorized {
		t.Fatalf("Cookie invalid + Bearer valid = %d, want 401", wBadCookie.Code)
	}

	// 3. Bearer invalid tanpa cookie -> 401
	if wBadBearer := doRequest("GET", "/api/me", "", "invalid.bearer.jwt"); wBadBearer.Code != http.StatusUnauthorized {
		t.Fatalf("Bearer invalid tanpa cookie = %d, want 401", wBadBearer.Code)
	}
}

func TestBrowserTokenStorage_NoWebStorageJWT(t *testing.T) {
	loginJSRaw, err := os.ReadFile("static/js/login.js")
	if err != nil {
		t.Fatalf("gagal membaca static/js/login.js: %v", err)
	}
	booksJSRaw, err := os.ReadFile("static/js/books.js")
	if err != nil {
		t.Fatalf("gagal membaca static/js/books.js: %v", err)
	}
	loginJS := string(loginJSRaw)
	booksJS := string(booksJSRaw)

	for _, forbidden := range []string{
		"localStorage.setItem('auth_token'",
		`localStorage.setItem("auth_token"`,
		"sessionStorage.setItem('auth_token'",
		`sessionStorage.setItem("auth_token"`,
		"data.token",
	} {
		if strings.Contains(loginJS, forbidden) {
			t.Fatalf("login.js masih menyimpan/mengakses JWT Web Storage: %s", forbidden)
		}
	}
	if !strings.Contains(loginJS, "credentials: 'same-origin'") || !strings.Contains(loginJS, "X-CSRF-Token") {
		t.Fatalf("login.js harus menggunakan credentials: 'same-origin' dan X-CSRF-Token")
	}

	for _, forbidden := range []string{
		"localStorage.getItem('auth_token'",
		`localStorage.getItem("auth_token"`,
		"sessionStorage.getItem('auth_token'",
		`sessionStorage.getItem("auth_token"`,
		"'Authorization'",
		`"Authorization"`,
	} {
		if strings.Contains(booksJS, forbidden) {
			t.Fatalf("books.js masih membaca/mengirim Authorization Bearer dari Web Storage: %s", forbidden)
		}
	}
	if !strings.Contains(booksJS, "credentials: 'same-origin'") || !strings.Contains(booksJS, "X-CSRF-Token") || !strings.Contains(booksJS, "/api/logout") {
		t.Fatalf("books.js harus mempertahankan credentials: 'same-origin', X-CSRF-Token, dan POST /api/logout")
	}
}

func assertValidRetryAfterHeader(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	ra := w.Header().Get("Retry-After")
	if ra == "" || strings.Contains(strings.ToLower(ra), "ns") {
		t.Fatalf("header Retry-After tidak valid: %q", ra)
	}
	secs, err := strconv.Atoi(ra)
	if err != nil || secs < 1 {
		t.Fatalf("header Retry-After harus integer detik >= 1, got %q (err=%v)", ra, err)
	}
}

func TestRateLimiter_TrustedProxyConcurrentAndEndpointCoverage(t *testing.T) {
	resetData()

	// 1. Konfigurasi TRUSTED_PROXIES malformed tidak boleh jatuh ke trust-all default Gin (fallback ke SetTrustedProxies(nil))
	t.Setenv("TRUSTED_PROXIES", "invalid-cidr/99")
	rSpoof := SetupRouter(RouterDeps{
		UserRepo:         testUsers,
		BookRepo:         testBooks,
		LoanRepo:         testLoans,
		PDFDir:           t.TempDir(),
		DisableRateLimit: false,
	})
	for i := 0; i < 20; i++ {
		req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("198.51.100.%d", i+1))
		req.Header.Set("X-Real-IP", fmt.Sprintf("198.51.100.%d", i+1))
		req.RemoteAddr = "203.0.113.50:12345"
		w := httptest.NewRecorder()
		rSpoof.ServeHTTP(w, req)
		if w.Code == http.StatusTooManyRequests {
			t.Fatalf("request ke-%d tidak boleh 429 sebelum limit 20", i+1)
		}
	}
	reqSpoofBlocked := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{}`))
	reqSpoofBlocked.Header.Set("Content-Type", "application/json")
	reqSpoofBlocked.Header.Set("X-Forwarded-For", "198.51.100.250")
	reqSpoofBlocked.Header.Set("X-Real-IP", "198.51.100.250")
	reqSpoofBlocked.RemoteAddr = "203.0.113.50:12345"
	wSpoofBlocked := httptest.NewRecorder()
	rSpoof.ServeHTTP(wSpoofBlocked, reqSpoofBlocked)
	if wSpoofBlocked.Code != http.StatusTooManyRequests {
		t.Fatalf("spoofed XFF/X-Real-IP saat TRUSTED_PROXIES invalid seharusnya tetap 429, got %d", wSpoofBlocked.Code)
	}
	assertValidRetryAfterHeader(t, wSpoofBlocked)

	// 2. Concurrent requests pada trusted proxy IP tervalidasi (25 concurrent -> tepat 20 lolos, 5 ditolak 429)
	t.Setenv("TRUSTED_PROXIES", "10.10.0.0/16")
	rTrusted := SetupRouter(RouterDeps{
		UserRepo:         testUsers,
		BookRepo:         testBooks,
		LoanRepo:         testLoans,
		PDFDir:           t.TempDir(),
		DisableRateLimit: false,
	})
	var wg sync.WaitGroup
	var mu sync.Mutex
	allowedCnt, limitedCnt := 0, 0
	for i := 0; i < 25; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Forwarded-For", "198.51.100.90")
			req.RemoteAddr = "10.10.1.5:44321"
			w := httptest.NewRecorder()
			rTrusted.ServeHTTP(w, req)
			mu.Lock()
			if w.Code == http.StatusTooManyRequests {
				limitedCnt++
				assertValidRetryAfterHeader(t, w)
			} else {
				allowedCnt++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if allowedCnt != 20 || limitedCnt != 5 {
		t.Fatalf("concurrent 25 reqs = (allowed=%d, 429=%d), want (20, 5)", allowedCnt, limitedCnt)
	}

	// 3. Limiter terpisah pada GET /api/csrf (60/m), GET /api/books/export (15/m), dan POST /api/books/:id/pdf (10/m)
	// Habiskan /api/csrf (60 ok, 61st 429) lalu pastikan /api/books/export & /api/books/:id/pdf tetap punya kuota sendiri
	adminToken := getTokenFor(t, "admin")
	for i := 0; i < 60; i++ {
		req := httptest.NewRequest("GET", "/api/csrf", nil)
		req.RemoteAddr = "203.0.113.88:9000"
		w := httptest.NewRecorder()
		rTrusted.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GET /api/csrf #%d = %d, want 200", i+1, w.Code)
		}
	}
	reqCSRF429 := httptest.NewRequest("GET", "/api/csrf", nil)
	reqCSRF429.RemoteAddr = "203.0.113.88:9000"
	wCSRF429 := httptest.NewRecorder()
	rTrusted.ServeHTTP(wCSRF429, reqCSRF429)
	if wCSRF429.Code != http.StatusTooManyRequests {
		t.Fatalf("GET /api/csrf #61 = %d, want 429", wCSRF429.Code)
	}
	assertValidRetryAfterHeader(t, wCSRF429)

	// Export CSV (15 ok, 16th 429) meski /api/csrf sudah 429 dari IP yang sama
	for i := 0; i < 15; i++ {
		req := httptest.NewRequest("GET", "/api/books/export", nil)
		req.Header.Set("Authorization", "Bearer "+adminToken)
		req.RemoteAddr = "203.0.113.88:9000"
		w := httptest.NewRecorder()
		rTrusted.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GET /api/books/export #%d = %d, want 200", i+1, w.Code)
		}
	}
	reqExp429 := httptest.NewRequest("GET", "/api/books/export", nil)
	reqExp429.Header.Set("Authorization", "Bearer "+adminToken)
	reqExp429.RemoteAddr = "203.0.113.88:9000"
	wExp429 := httptest.NewRecorder()
	rTrusted.ServeHTTP(wExp429, reqExp429)
	if wExp429.Code != http.StatusTooManyRequests {
		t.Fatalf("GET /api/books/export #16 = %d, want 429", wExp429.Code)
	}
	assertValidRetryAfterHeader(t, wExp429)

	// PDF upload limiter (10 lolos limiter, 11th 429) meski CSRF & Export sudah 429 dari IP yang sama
	for i := 0; i < 10; i++ {
		req := httptest.NewRequest("POST", "/api/books/1/pdf", nil)
		req.Header.Set("Authorization", "Bearer "+adminToken)
		req.RemoteAddr = "203.0.113.88:9000"
		w := httptest.NewRecorder()
		rTrusted.ServeHTTP(w, req)
		if w.Code == http.StatusTooManyRequests {
			t.Fatalf("POST /api/books/1/pdf #%d tidak boleh 429 sebelum limit 10", i+1)
		}
	}
	reqPDF429 := httptest.NewRequest("POST", "/api/books/1/pdf", nil)
	reqPDF429.Header.Set("Authorization", "Bearer "+adminToken)
	reqPDF429.RemoteAddr = "203.0.113.88:9000"
	wPDF429 := httptest.NewRecorder()
	rTrusted.ServeHTTP(wPDF429, reqPDF429)
	if wPDF429.Code != http.StatusTooManyRequests {
		t.Fatalf("POST /api/books/1/pdf #11 = %d, want 429", wPDF429.Code)
	}
	assertValidRetryAfterHeader(t, wPDF429)
}

func TestCORSMiddleware_IntegrationAndCSRFInteraction(t *testing.T) {
	resetData()
	t.Setenv("GIN_MODE", "release")
	t.Setenv("ALLOWED_ORIGINS", "https://trusted-client.example")
	t.Setenv("TRUSTED_PROXIES", "")

	r := setupRouterWithRepos(testUsers, testBooks)
	adminToken := getTokenFor(t, "admin")

	// 1. CORS allowlist mengizinkan Bearer API dari origin di allowlist dan menyertakan Vary: Origin
	reqOK := httptest.NewRequest("GET", "/api/books", nil)
	reqOK.Header.Set("Origin", "https://trusted-client.example")
	reqOK.Header.Set("Authorization", "Bearer "+adminToken)
	wOK := httptest.NewRecorder()
	r.ServeHTTP(wOK, reqOK)
	if wOK.Code != http.StatusOK || wOK.Header().Get("Access-Control-Allow-Origin") != "https://trusted-client.example" {
		t.Fatalf("allowed origin GET /api/books = (%d, ACAO=%q)", wOK.Code, wOK.Header().Get("Access-Control-Allow-Origin"))
	}

	// 2. Foreign origin tidak mendapat ACAO, dan mutasi CSRF tetap memblokir foreign Origin dengan 403
	reqBadCORS := httptest.NewRequest("GET", "/api/books", nil)
	reqBadCORS.Header.Set("Origin", "https://evil.example")
	reqBadCORS.Header.Set("Authorization", "Bearer "+adminToken)
	wBadCORS := httptest.NewRecorder()
	r.ServeHTTP(wBadCORS, reqBadCORS)
	if wBadCORS.Header().Get("Access-Control-Allow-Origin") != "" || !strings.Contains(strings.Join(wBadCORS.Header().Values("Vary"), ","), "Origin") {
		t.Fatalf("foreign origin tidak boleh mendapat ACAO dan wajib Vary: Origin, got ACAO=%q Vary=%v", wBadCORS.Header().Get("Access-Control-Allow-Origin"), wBadCORS.Header().Values("Vary"))
	}

	reqCSRFBad := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{}`))
	reqCSRFBad.Header.Set("Origin", "https://evil.example")
	reqCSRFBad.Header.Set("Content-Type", "application/json")
	wCSRFBad := httptest.NewRecorder()
	r.ServeHTTP(wCSRFBad, reqCSRFBad)
	if wCSRFBad.Code != http.StatusForbidden {
		t.Fatalf("CSRF harus tetap menolak foreign origin 403, got %d", wCSRFBad.Code)
	}
}

func assertRouteSecurityHeaders(t *testing.T, label string, hdr http.Header, wantHSTS bool) {
	t.Helper()
	if got := hdr.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("%s: X-Content-Type-Options = %q, want nosniff", label, got)
	}
	if got := hdr.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("%s: X-Frame-Options = %q, want DENY", label, got)
	}
	if got := hdr.Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
		t.Fatalf("%s: Referrer-Policy = %q, want strict-origin-when-cross-origin", label, got)
	}
	const wantPerm = "camera=(), microphone=(), geolocation=(), payment=(), usb=(), bluetooth=(), accelerometer=(), gyroscope=(), magnetometer=(), fullscreen=()"
	if got := hdr.Get("Permissions-Policy"); got != wantPerm {
		t.Fatalf("%s: Permissions-Policy = %q, want %q", label, got, wantPerm)
	}
	csp := hdr.Get("Content-Security-Policy")
	for _, part := range []string{
		"default-src 'self'",
		"script-src 'self'",
		"style-src 'self' https://fonts.googleapis.com",
		"style-src-attr 'none'",
		"font-src 'self' https://fonts.gstatic.com",
		"img-src 'self' data: blob:",
		"frame-src 'self' blob:",
		"connect-src 'self'",
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
		"frame-ancestors 'none'",
	} {
		if !strings.Contains(csp, part) {
			t.Fatalf("%s: CSP tidak memuat %q: %q", label, part, csp)
		}
	}
	for _, forbidden := range []string{"'unsafe-inline'", "'unsafe-eval'"} {
		if strings.Contains(csp, forbidden) {
			t.Fatalf("%s: CSP masih memuat %s: %q", label, forbidden, csp)
		}
	}
	hsts := hdr.Get("Strict-Transport-Security")
	if wantHSTS && hsts != "max-age=31536000" {
		t.Fatalf("%s: Strict-Transport-Security = %q, want max-age=31536000", label, hsts)
	}
	if !wantHSTS && hsts != "" {
		t.Fatalf("%s: Strict-Transport-Security tidak boleh dikirim pada koneksi non-HTTPS, got %q", label, hsts)
	}
}

func TestTemplates_ZeroInlineStylesAndScripts(t *testing.T) {
	styleAttrRe := regexp.MustCompile(`(?i)\sstyle\s*=`)
	inlineStyleTagRe := regexp.MustCompile(`(?i)<\s*style\b`)
	inlineEventRe := regexp.MustCompile(`(?i)\son[a-z]+\s*=`)
	scriptTagRe := regexp.MustCompile(`(?is)<\s*script\b([^>]*)>`)
	srcAttrRe := regexp.MustCompile(`(?i)\bsrc\s*=`)

	for _, tmplPath := range []string{"templates/login.html", "templates/books.html"} {
		raw, err := os.ReadFile(tmplPath)
		if err != nil {
			t.Fatalf("gagal membaca %s: %v", tmplPath, err)
		}
		html := string(raw)
		if styleAttrRe.MatchString(html) {
			t.Fatalf("%s masih mengandung atribut inline style=", tmplPath)
		}
		if inlineStyleTagRe.MatchString(html) {
			t.Fatalf("%s masih mengandung tag inline <style>", tmplPath)
		}
		if inlineEventRe.MatchString(html) {
			t.Fatalf("%s masih mengandung atribut inline event handler (on*=)", tmplPath)
		}
		for _, match := range scriptTagRe.FindAllStringSubmatch(html, -1) {
			if !srcAttrRe.MatchString(match[1]) {
				t.Fatalf("%s masih mengandung tag <script> inline tanpa src=: %s", tmplPath, match[0])
			}
		}
	}
}

func TestSecurityHeaders_FullRouteErrorStaticAndPDFCoverage(t *testing.T) {
	resetData()
	t.Setenv("TRUSTED_PROXIES", "127.0.0.1/32")
	t.Setenv("ALLOWED_ORIGINS", "http://localhost:3000")

	pdfDir := t.TempDir()
	r := SetupRouter(RouterDeps{
		UserRepo:         testUsers,
		BookRepo:         testBooks,
		PDFDir:           pdfDir,
		DisableRateLimit: false,
	})
	adminToken := getTokenFor(t, "admin")

	// Unggah PDF valid untuk menguji endpoint PDF inline & download
	pdfPayload := []byte("%PDF-1.4\n1 0 obj<</Type/Catalog>>endobj\n%%EOF\n")
	wUp := makePDFRequest(t, r, "POST", "/api/books/1/pdf", "pdf", "sec-check.pdf", pdfPayload, adminToken)
	if wUp.Code != http.StatusOK {
		t.Fatalf("upload PDF gagal: status=%d body=%s", wUp.Code, wUp.Body.String())
	}

	// Buat cookie session/auth valid untuk uji halaman HTML SSR & 403 CSRF
	reqCSRF := httptest.NewRequest("GET", "/api/csrf", nil)
	reqCSRF.RemoteAddr = "198.51.100.10:1234"
	wCSRF := httptest.NewRecorder()
	r.ServeHTTP(wCSRF, reqCSRF)
	assertRouteSecurityHeaders(t, "GET /api/csrf (200 HTTP)", wCSRF.Header(), false)
	var csrfResp struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.Unmarshal(wCSRF.Body.Bytes(), &csrfResp); err != nil || csrfResp.CSRFToken == "" {
		t.Fatalf("gagal membaca csrf_token: err=%v", err)
	}
	reqLogin := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"username":"admin","password":"admin123"}`))
	reqLogin.RemoteAddr = "198.51.100.10:1234"
	reqLogin.Header.Set("Content-Type", "application/json")
	reqLogin.Header.Set("X-CSRF-Token", csrfResp.CSRFToken)
	for _, ck := range wCSRF.Result().Cookies() {
		reqLogin.AddCookie(ck)
	}
	wLogin := httptest.NewRecorder()
	r.ServeHTTP(wLogin, reqLogin)
	if wLogin.Code != http.StatusOK {
		t.Fatalf("login gagal: status=%d body=%s", wLogin.Code, wLogin.Body.String())
	}
	authCookies := wLogin.Result().Cookies()

	sendReq := func(method, path, body, bearer string, cookies []*http.Cookie, remoteAddr, xfp string, directTLS bool) *httptest.ResponseRecorder {
		var bodyReader *strings.Reader
		if body != "" {
			bodyReader = strings.NewReader(body)
		} else {
			bodyReader = strings.NewReader("")
		}
		req := httptest.NewRequest(method, path, bodyReader)
		req.RemoteAddr = remoteAddr
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		for _, ck := range cookies {
			req.AddCookie(ck)
		}
		if xfp != "" {
			req.Header.Set("X-Forwarded-Proto", xfp)
		}
		if directTLS {
			req.TLS = &tls.ConnectionState{HandshakeComplete: true}
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 1. HTML, API, Redirect 302, Error 400/401/403/404, Static & PDF pada HTTP biasa (HSTS harus kosong)
	httpChecks := []struct {
		name       string
		method     string
		path       string
		body       string
		bearer     string
		cookies    []*http.Cookie
		wantStatus int
		wantMIME   string
		wantDisp   string
	}{
		{name: "html_login_200", method: "GET", path: "/login", wantStatus: http.StatusOK, wantMIME: "text/html"},
		{name: "html_root_302", method: "GET", path: "/", wantStatus: http.StatusFound},
		{name: "html_books_200_auth", method: "GET", path: "/books", cookies: authCookies, wantStatus: http.StatusOK, wantMIME: "text/html"},
		{name: "html_login_302_auth", method: "GET", path: "/login", cookies: authCookies, wantStatus: http.StatusFound},
		{name: "health_200", method: "GET", path: "/health", wantStatus: http.StatusOK, wantMIME: "application/json"},
		{name: "api_me_200", method: "GET", path: "/api/me", bearer: adminToken, wantStatus: http.StatusOK, wantMIME: "application/json"},
		{name: "api_books_400", method: "POST", path: "/api/books", body: `{}`, bearer: adminToken, wantStatus: http.StatusBadRequest, wantMIME: "application/json"},
		{name: "api_me_401", method: "GET", path: "/api/me", wantStatus: http.StatusUnauthorized, wantMIME: "application/json"},
		{name: "api_books_403_nocsrf", method: "POST", path: "/api/books", body: `{"title":"x","author":"y"}`, cookies: authCookies, wantStatus: http.StatusForbidden, wantMIME: "application/json"},
		{name: "route_404", method: "GET", path: "/tidak-ditemukan-03er", wantStatus: http.StatusNotFound, wantMIME: "application/json"},
		{name: "static_js", method: "GET", path: "/static/js/books.js", wantStatus: http.StatusOK, wantMIME: "javascript"},
		{name: "static_css", method: "GET", path: "/static/css/books.css", wantStatus: http.StatusOK, wantMIME: "text/css"},
		{name: "static_three", method: "GET", path: "/static/vendor/three.module.min.js", wantStatus: http.StatusOK, wantMIME: "javascript"},
		{name: "static_favicon", method: "GET", path: "/favicon.ico", wantStatus: http.StatusOK},
		{name: "pdf_inline", method: "GET", path: "/api/books/1/pdf", bearer: adminToken, wantStatus: http.StatusOK, wantMIME: "application/pdf", wantDisp: "inline;"},
		{name: "pdf_download", method: "GET", path: "/api/books/1/pdf?download=1", bearer: adminToken, wantStatus: http.StatusOK, wantMIME: "application/pdf", wantDisp: "attachment;"},
	}

	for _, tc := range httpChecks {
		w := sendReq(tc.method, tc.path, tc.body, tc.bearer, tc.cookies, "198.51.100.10:1234", "", false)
		if w.Code != tc.wantStatus {
			t.Fatalf("%s: status = %d, want %d (body=%s)", tc.name, w.Code, tc.wantStatus, w.Body.String())
		}
		assertRouteSecurityHeaders(t, tc.name, w.Header(), false)
		if tc.wantMIME != "" && !strings.Contains(strings.ToLower(w.Header().Get("Content-Type")), tc.wantMIME) {
			t.Fatalf("%s: Content-Type = %q, want contains %q", tc.name, w.Header().Get("Content-Type"), tc.wantMIME)
		}
		if tc.wantDisp != "" && !strings.HasPrefix(w.Header().Get("Content-Disposition"), tc.wantDisp) {
			t.Fatalf("%s: Content-Disposition = %q, want prefix %q", tc.name, w.Header().Get("Content-Disposition"), tc.wantDisp)
		}
	}

	// 2. Error 429 pada /api/csrf tetap membawa security headers penuh
	var w429 *httptest.ResponseRecorder
	for i := 1; i <= 61; i++ {
		w429 = sendReq("GET", "/api/csrf", "", "", nil, "198.51.100.88:4444", "", false)
	}
	if w429.Code != http.StatusTooManyRequests {
		t.Fatalf("rate limit /api/csrf #61 status = %d, want 429", w429.Code)
	}
	assertRouteSecurityHeaders(t, "api_csrf_429", w429.Header(), false)

	// 3. Direct TLS & Trusted Proxy HTTPS menyertakan HSTS pada HTML, API, Redirect, Error, Static & PDF; untrusted spoof ditolak
	for _, tc := range []struct {
		name       string
		path       string
		bearer     string
		remoteAddr string
		xfp        string
		directTLS  bool
		wantHSTS   bool
	}{
		{name: "direct_tls_html", path: "/login", remoteAddr: "198.51.100.10:1234", directTLS: true, wantHSTS: true},
		{name: "trusted_proxy_https_redirect", path: "/", remoteAddr: "127.0.0.1:443", xfp: "https", wantHSTS: true},
		{name: "trusted_proxy_https_404", path: "/tidak-ada", remoteAddr: "127.0.0.1:443", xfp: "https", wantHSTS: true},
		{name: "trusted_proxy_https_static", path: "/static/css/login.css", remoteAddr: "127.0.0.1:443", xfp: "https", wantHSTS: true},
		{name: "trusted_proxy_https_pdf", path: "/api/books/1/pdf", bearer: adminToken, remoteAddr: "127.0.0.1:443", xfp: "https", wantHSTS: true},
		{name: "trusted_proxy_http_no_hsts", path: "/health", remoteAddr: "127.0.0.1:80", xfp: "http", wantHSTS: false},
		{name: "untrusted_proxy_spoof_no_hsts", path: "/health", remoteAddr: "198.51.100.10:443", xfp: "https", wantHSTS: false},
	} {
		w := sendReq("GET", tc.path, "", tc.bearer, nil, tc.remoteAddr, tc.xfp, tc.directTLS)
		assertRouteSecurityHeaders(t, tc.name, w.Header(), tc.wantHSTS)
	}
}
