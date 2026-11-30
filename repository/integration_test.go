package repository_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lysonmnk/rest-api-gin/handlers"
	"github.com/lysonmnk/rest-api-gin/migrations"
	"github.com/lysonmnk/rest-api-gin/models"
	"github.com/lysonmnk/rest-api-gin/repository"
	"github.com/lysonmnk/rest-api-gin/services"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func openTestPostgres(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TEST_DB_DSN tidak diset; melewati integration test PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{TranslateError: true})
	if err != nil {
		t.Fatalf("gagal terhubung ke TEST_DB_DSN: %v", err)
	}
	migrations.RunMigrations(db)
	return db
}

func createTestUser(t *testing.T, db *gorm.DB, prefix string) models.User {
	t.Helper()
	uname := fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	u := models.User{
		Username:     uname,
		Password:     "hashed-test-password",
		FullName:     uname,
		Role:         models.RoleMember,
		TokenVersion: 1,
	}
	if err := db.Create(&u).Error; err != nil {
		t.Fatalf("gagal membuat user uji %s: %v", uname, err)
	}
	t.Cleanup(func() {
		db.Where("user_id = ?", u.ID).Delete(&models.Loan{})
		db.Delete(&models.User{}, u.ID)
	})
	return u
}

func createTestBook(t *testing.T, db *gorm.DB, title string, stock int) models.Book {
	t.Helper()
	b := models.Book{
		Title:    fmt.Sprintf("%s_%d", title, time.Now().UnixNano()),
		Author:   "PG Tester",
		Category: "Sistem",
		Stock:    stock,
	}
	if err := db.Create(&b).Error; err != nil {
		t.Fatalf("gagal membuat buku uji: %v", err)
	}
	t.Cleanup(func() {
		db.Where("book_id = ?", b.ID).Delete(&models.Loan{})
		db.Delete(&models.Book{}, b.ID)
	})
	return b
}

func TestPostgres_BorrowLimitConcurrency(t *testing.T) {
	db := openTestPostgres(t)
	loanRepo := repository.NewLoanRepository(db)
	user := createTestUser(t, db, "pg_limit")

	books := make([]models.Book, 6)
	for i := 0; i < 6; i++ {
		books[i] = createTestBook(t, db, fmt.Sprintf("LimitBook_%d", i), 5)
	}

	// Buat 4 pinjaman aktif terlebih dahulu
	for i := 0; i < 4; i++ {
		if _, err := loanRepo.BorrowAtomic(user.ID, user.Username, user.FullName, books[i].ID, 7, 5); err != nil {
			t.Fatalf("pinjam awal #%d gagal: %v", i+1, err)
		}
	}

	// Dua permintaan bersamaan untuk 2 buku berbeda harus membatasi total aktif tepat 5
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	succeeded := 0
	limitErrors := 0
	var otherErrs []error

	for _, idx := range []int{4, 5} {
		wg.Add(1)
		go func(bid uint) {
			defer wg.Done()
			<-start
			_, err := loanRepo.BorrowAtomic(user.ID, user.Username, user.FullName, bid, 7, 5)
			mu.Lock()
			switch {
			case err == nil:
				succeeded++
			case err == repository.ErrBorrowLimitReached:
				limitErrors++
			default:
				otherErrs = append(otherErrs, err)
			}
			mu.Unlock()
		}(books[idx].ID)
	}
	close(start)
	wg.Wait()

	if len(otherErrs) > 0 {
		t.Fatalf("unexpected errors: %v", otherErrs)
	}
	if succeeded != 1 || limitErrors != 1 {
		t.Fatalf("borrow limit race: succeeded=%d limitErrors=%d, want 1 & 1", succeeded, limitErrors)
	}

	var activeCount int64
	if err := db.Model(&models.Loan{}).Where("user_id = ? AND status = ?", user.ID, models.LoanStatusBorrowed).Count(&activeCount).Error; err != nil {
		t.Fatalf("gagal menghitung pinjaman aktif: %v", err)
	}
	if activeCount != 5 {
		t.Fatalf("total pinjaman aktif = %d, want tepat 5", activeCount)
	}
}

func TestPostgres_DuplicateBorrowConcurrency(t *testing.T) {
	db := openTestPostgres(t)
	loanRepo := repository.NewLoanRepository(db)
	user := createTestUser(t, db, "pg_dup")
	book := createTestBook(t, db, "DupBook", 5)

	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	succeeded := 0
	dupErrors := 0
	var otherErrs []error

	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := loanRepo.BorrowAtomic(user.ID, user.Username, user.FullName, book.ID, 7, 5)
			mu.Lock()
			switch {
			case err == nil:
				succeeded++
			case err == repository.ErrAlreadyBorrowed:
				dupErrors++
			default:
				otherErrs = append(otherErrs, err)
			}
			mu.Unlock()
		}()
	}
	close(start)
	wg.Wait()

	if len(otherErrs) > 0 {
		t.Fatalf("unexpected errors: %v", otherErrs)
	}
	if succeeded != 1 || dupErrors != 1 {
		t.Fatalf("duplicate borrow race: succeeded=%d dupErrors=%d, want 1 & 1", succeeded, dupErrors)
	}

	var freshBook models.Book
	db.First(&freshBook, book.ID)
	if freshBook.Stock != 4 {
		t.Fatalf("stok buku = %d, want 4", freshBook.Stock)
	}
}

func TestPostgres_LastStockConcurrency(t *testing.T) {
	db := openTestPostgres(t)
	loanRepo := repository.NewLoanRepository(db)
	book := createTestBook(t, db, "LastStockBook", 1)

	const workers = 5
	users := make([]models.User, workers)
	for i := 0; i < workers; i++ {
		users[i] = createTestUser(t, db, fmt.Sprintf("pg_last_%d", i))
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	succeeded := 0
	outOfStock := 0
	var otherErrs []error

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(u models.User) {
			defer wg.Done()
			<-start
			_, err := loanRepo.BorrowAtomic(u.ID, u.Username, u.FullName, book.ID, 7, 5)
			mu.Lock()
			switch {
			case err == nil:
				succeeded++
			case err == repository.ErrBookOutOfStock:
				outOfStock++
			default:
				otherErrs = append(otherErrs, err)
			}
			mu.Unlock()
		}(users[i])
	}
	close(start)
	wg.Wait()

	if len(otherErrs) > 0 {
		t.Fatalf("unexpected errors: %v", otherErrs)
	}
	if succeeded != 1 || outOfStock != workers-1 {
		t.Fatalf("last stock race: succeeded=%d outOfStock=%d, want 1 & %d", succeeded, outOfStock, workers-1)
	}

	var fresh models.Book
	db.First(&fresh, book.ID)
	if fresh.Stock != 0 {
		t.Fatalf("stok akhir = %d, want 0", fresh.Stock)
	}
}

func TestPostgres_ConcurrentReturn(t *testing.T) {
	db := openTestPostgres(t)
	loanRepo := repository.NewLoanRepository(db)
	user := createTestUser(t, db, "pg_ret")
	book := createTestBook(t, db, "ReturnBook", 3)

	loan, err := loanRepo.BorrowAtomic(user.ID, user.Username, user.FullName, book.ID, 7, 5)
	if err != nil {
		t.Fatalf("borrow awal gagal: %v", err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	succeeded := 0
	alreadyReturned := 0
	var otherErrs []error

	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := loanRepo.ReturnAtomic(loan.ID, user.ID, false)
			mu.Lock()
			switch {
			case err == nil:
				succeeded++
			case err == repository.ErrLoanAlreadyReturned:
				alreadyReturned++
			default:
				otherErrs = append(otherErrs, err)
			}
			mu.Unlock()
		}()
	}
	close(start)
	wg.Wait()

	if len(otherErrs) > 0 {
		t.Fatalf("unexpected errors: %v", otherErrs)
	}
	if succeeded != 1 || alreadyReturned != 3 {
		t.Fatalf("concurrent return: succeeded=%d alreadyReturned=%d, want 1 & 3", succeeded, alreadyReturned)
	}

	var fresh models.Book
	db.First(&fresh, book.ID)
	if fresh.Stock != 3 {
		t.Fatalf("stok setelah return = %d, want 3 (hanya bertambah satu kali)", fresh.Stock)
	}
}

func TestPostgres_ConcurrentStockAdjustment(t *testing.T) {
	db := openTestPostgres(t)
	bookRepo := repository.NewBookRepository(db)
	book := createTestBook(t, db, "AdjustStockBook", 10)

	if _, err := bookRepo.AdjustStock(book.ID, -100); err != repository.ErrInsufficientStock {
		t.Fatalf("expected ErrInsufficientStock, got %v", err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	var errs []error
	var mu sync.Mutex

	// 6 x (+2) = +12, 4 x (-1) = -4 => stok akhir harus tepat 18
	deltas := []int{2, 2, 2, 2, 2, 2, -1, -1, -1, -1}
	for _, d := range deltas {
		wg.Add(1)
		go func(delta int) {
			defer wg.Done()
			<-start
			if _, err := bookRepo.AdjustStock(book.ID, delta); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}(d)
	}
	close(start)
	wg.Wait()

	if len(errs) > 0 {
		t.Fatalf("concurrent AdjustStock failed: %v", errs)
	}

	fresh, err := bookRepo.FindByID(book.ID)
	if err != nil {
		t.Fatalf("FindByID gagal: %v", err)
	}
	if fresh.Stock != 18 {
		t.Fatalf("stok akhir = %d, want 18", fresh.Stock)
	}
}

func TestPostgres_MixedLockingConcurrency(t *testing.T) {
	db := openTestPostgres(t)
	loanRepo := repository.NewLoanRepository(db)
	bookRepo := repository.NewBookRepository(db)

	u1 := createTestUser(t, db, "pg_mix_1")
	u2 := createTestUser(t, db, "pg_mix_2")
	u3 := createTestUser(t, db, "pg_mix_3")
	b1 := createTestBook(t, db, "MixBook_1", 5)
	b2 := createTestBook(t, db, "MixBook_2", 5)

	// Buat 2 pinjaman aktif awal yang akan dikembalikan secara bersamaan dengan peminjaman & adjust stok baru
	l1, err := loanRepo.BorrowAtomic(u1.ID, u1.Username, u1.FullName, b1.ID, 7, 5)
	if err != nil {
		t.Fatalf("seed loan 1 gagal: %v", err)
	}
	l2, err := loanRepo.BorrowAtomic(u2.ID, u2.Username, u2.FullName, b2.ID, 7, 5)
	if err != nil {
		t.Fatalf("seed loan 2 gagal: %v", err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	var unexpected []error
	adjustSuccess := 0

	ops := []func(){
		func() {
			if _, err := loanRepo.ReturnAtomic(l1.ID, u1.ID, false); err != nil {
				mu.Lock(); unexpected = append(unexpected, err); mu.Unlock()
			}
		},
		func() {
			if _, err := loanRepo.ReturnAtomic(l2.ID, u2.ID, false); err != nil {
				mu.Lock(); unexpected = append(unexpected, err); mu.Unlock()
			}
		},
		func() {
			if _, err := loanRepo.BorrowAtomic(u3.ID, u3.Username, u3.FullName, b1.ID, 7, 5); err != nil {
				mu.Lock(); unexpected = append(unexpected, err); mu.Unlock()
			}
		},
		func() {
			if _, err := loanRepo.BorrowAtomic(u3.ID, u3.Username, u3.FullName, b2.ID, 7, 5); err != nil {
				mu.Lock(); unexpected = append(unexpected, err); mu.Unlock()
			}
		},
		func() {
			if _, err := bookRepo.AdjustStock(b1.ID, 2); err != nil {
				mu.Lock(); unexpected = append(unexpected, err); mu.Unlock()
			} else {
				mu.Lock(); adjustSuccess += 2; mu.Unlock()
			}
		},
		func() {
			if _, err := bookRepo.AdjustStock(b2.ID, 3); err != nil {
				mu.Lock(); unexpected = append(unexpected, err); mu.Unlock()
			} else {
				mu.Lock(); adjustSuccess += 3; mu.Unlock()
			}
		},
	}

	for _, fn := range ops {
		wg.Add(1)
		go func(f func()) {
			defer wg.Done()
			<-start
			f()
		}(fn)
	}
	close(start)
	wg.Wait()

	if len(unexpected) > 0 {
		t.Fatalf("deadlock/error pada operasi campuran konkuren: %v", unexpected)
	}

	var fb1, fb2 models.Book
	db.First(&fb1, b1.ID)
	db.First(&fb2, b2.ID)
	// b1 awal 5: u1 borrow(-1) -> u1 return(+1) & u3 borrow(-1) & adjust(+2) = 6
	// b2 awal 5: u2 borrow(-1) -> u2 return(+1) & u3 borrow(-1) & adjust(+3) = 7
	if fb1.Stock != 6 || fb2.Stock != 7 {
		t.Fatalf("inkonsistensi stok pasca mixed locking: b1=%d (want 6), b2=%d (want 7)", fb1.Stock, fb2.Stock)
	}
}

func TestPostgres_BorrowRollback_Trigger(t *testing.T) {
	db := openTestPostgres(t)
	loanRepo := repository.NewLoanRepository(db)
	user := createTestUser(t, db, "pg_rb_borrow")
	book := createTestBook(t, db, "RollbackBorrowBook", 4)

	suffix := time.Now().UnixNano()
	fnName := fmt.Sprintf("fail_loan_insert_%d", suffix)
	trigName := fmt.Sprintf("trg_fail_loan_insert_%d", suffix)

	createTrigSQL := fmt.Sprintf(`
		CREATE OR REPLACE FUNCTION %s() RETURNS trigger AS $$
		BEGIN
			IF NEW.book_id = %d THEN
				RAISE EXCEPTION 'simulated loan insert failure' USING ERRCODE = 'P0001';
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql;
		CREATE TRIGGER %s BEFORE INSERT ON loans FOR EACH ROW EXECUTE FUNCTION %s();
	`, fnName, book.ID, trigName, fnName)

	if err := db.Exec(createTrigSQL).Error; err != nil {
		t.Fatalf("gagal memasang trigger rollback test: %v", err)
	}
	t.Cleanup(func() {
		db.Exec(fmt.Sprintf("DROP TRIGGER IF EXISTS %s ON loans; DROP FUNCTION IF EXISTS %s();", trigName, fnName))
	})

	_, err := loanRepo.BorrowAtomic(user.ID, user.Username, user.FullName, book.ID, 7, 5)
	if err == nil {
		t.Fatalf("expected BorrowAtomic to fail due to test trigger, but succeeded")
	}

	var freshBook models.Book
	db.First(&freshBook, book.ID)
	if freshBook.Stock != 4 {
		t.Fatalf("stok tidak ter-rollback setelah gagal insert Loan: stock=%d, want 4", freshBook.Stock)
	}

	var loanCount int64
	db.Model(&models.Loan{}).Where("book_id = ?", book.ID).Count(&loanCount)
	if loanCount != 0 {
		t.Fatalf("seharusnya 0 loan tercipta setelah rollback, got %d", loanCount)
	}
}

func TestPostgres_ReturnRollback_Trigger(t *testing.T) {
	db := openTestPostgres(t)
	loanRepo := repository.NewLoanRepository(db)
	user := createTestUser(t, db, "pg_rb_ret")
	book := createTestBook(t, db, "RollbackReturnBook", 2)

	loan, err := loanRepo.BorrowAtomic(user.ID, user.Username, user.FullName, book.ID, 7, 5)
	if err != nil {
		t.Fatalf("pinjam awal gagal: %v", err)
	}

	suffix := time.Now().UnixNano()
	fnName := fmt.Sprintf("fail_book_stock_inc_%d", suffix)
	trigName := fmt.Sprintf("trg_fail_book_stock_inc_%d", suffix)

	createTrigSQL := fmt.Sprintf(`
		CREATE OR REPLACE FUNCTION %s() RETURNS trigger AS $$
		BEGIN
			IF NEW.id = %d AND NEW.stock > OLD.stock THEN
				RAISE EXCEPTION 'simulated stock increment failure' USING ERRCODE = 'P0001';
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql;
		CREATE TRIGGER %s BEFORE UPDATE ON books FOR EACH ROW EXECUTE FUNCTION %s();
	`, fnName, book.ID, trigName, fnName)

	if err := db.Exec(createTrigSQL).Error; err != nil {
		t.Fatalf("gagal memasang trigger rollback return: %v", err)
	}
	t.Cleanup(func() {
		db.Exec(fmt.Sprintf("DROP TRIGGER IF EXISTS %s ON books; DROP FUNCTION IF EXISTS %s();", trigName, fnName))
	})

	_, err = loanRepo.ReturnAtomic(loan.ID, user.ID, false)
	if err == nil {
		t.Fatalf("expected ReturnAtomic to fail due to stock update failure trigger")
	}

	var freshLoan models.Loan
	db.First(&freshLoan, loan.ID)
	if freshLoan.Status != models.LoanStatusBorrowed || freshLoan.ReturnedAt != nil {
		t.Fatalf("status loan tidak ter-rollback ke borrowed: status=%s returned_at=%v", freshLoan.Status, freshLoan.ReturnedAt)
	}

	var freshBook models.Book
	db.First(&freshBook, book.ID)
	if freshBook.Stock != 1 {
		t.Fatalf("stok buku berubah meski return gagal: stock=%d, want 1", freshBook.Stock)
	}
}

func openIsolatedSchemaPostgres(t *testing.T, adminDB *gorm.DB, schema string) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TEST_DB_DSN tidak diset; melewati integration test PostgreSQL")
	}
	if err := adminDB.Exec(fmt.Sprintf("CREATE SCHEMA %s", schema)).Error; err != nil {
		t.Fatalf("gagal membuat schema terisolasi %s: %v", schema, err)
	}
	t.Cleanup(func() {
		_ = adminDB.Exec(fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema)).Error
	})

	schemaDSN := dsn
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		schemaDSN = dsn + sep + "search_path=" + schema
	} else {
		schemaDSN = dsn + " search_path=" + schema
	}

	sDB, err := gorm.Open(postgres.Open(schemaDSN), &gorm.Config{TranslateError: true})
	if err != nil {
		t.Fatalf("gagal membuka koneksi schema %s: %v", schema, err)
	}
	t.Cleanup(func() {
		if sqlDB, err := sDB.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return sDB
}

func TestPostgres_DeleteBook_PolicyAndPDFPreserved(t *testing.T) {
	db := openTestPostgres(t)
	gin.SetMode(gin.TestMode)

	bookRepo := repository.NewBookRepository(db)
	loanRepo := repository.NewLoanRepository(db)
	pdfDir := t.TempDir()
	bookSvc := services.NewBookService(bookRepo, loanRepo, pdfDir)
	bookHandler := handlers.NewBookHandler(bookSvc)

	r := gin.New()
	r.DELETE("/api/books/:id", bookHandler.DeleteBook)

	user := createTestUser(t, db, "pg_del_user")

	// A. Buku tanpa riwayat Loan + file PDF -> DELETE berhasil 204, PDF ikut terhapus.
	freeBook := createTestBook(t, db, "DeleteFreeBook", 2)
	freePDFName := fmt.Sprintf("free_%d.pdf", freeBook.ID)
	freePDFPath := filepath.Join(pdfDir, freePDFName)
	if err := os.WriteFile(freePDFPath, []byte("%PDF-1.4\n%free\n"), 0o600); err != nil {
		t.Fatalf("gagal menulis PDF uji: %v", err)
	}
	if _, err := bookRepo.UpdatePDF(freeBook.ID, "free.pdf", 12, freePDFName); err != nil {
		t.Fatalf("gagal UpdatePDF freeBook: %v", err)
	}

	reqFree := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/books/%d", freeBook.ID), nil)
	wFree := httptest.NewRecorder()
	r.ServeHTTP(wFree, reqFree)
	if wFree.Code != http.StatusNoContent {
		t.Fatalf("delete buku tanpa riwayat = %d, want 204 (%s)", wFree.Code, wFree.Body.String())
	}
	if _, err := os.Stat(freePDFPath); !os.IsNotExist(err) {
		t.Fatalf("PDF buku yang berhasil dihapus seharusnya ikut terhapus, err=%v", err)
	}

	// B. Buku dengan pinjaman aktif -> ditolak HTTP 409 dan PDF tidak terhapus.
	histBook := createTestBook(t, db, "DeleteHistBook", 2)
	histPDFName := fmt.Sprintf("hist_%d.pdf", histBook.ID)
	histPDFPath := filepath.Join(pdfDir, histPDFName)
	if err := os.WriteFile(histPDFPath, []byte("%PDF-1.4\n%hist\n"), 0o600); err != nil {
		t.Fatalf("gagal menulis PDF uji histori: %v", err)
	}
	if _, err := bookRepo.UpdatePDF(histBook.ID, "hist.pdf", 12, histPDFName); err != nil {
		t.Fatalf("gagal UpdatePDF histBook: %v", err)
	}

	loan, err := loanRepo.BorrowAtomic(user.ID, user.Username, user.FullName, histBook.ID, 7, 5)
	if err != nil {
		t.Fatalf("BorrowAtomic gagal: %v", err)
	}

	reqActive := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/books/%d", histBook.ID), nil)
	wActive := httptest.NewRecorder()
	r.ServeHTTP(wActive, reqActive)
	if wActive.Code != http.StatusConflict {
		t.Fatalf("delete buku dengan active loan = %d, want 409 (%s)", wActive.Code, wActive.Body.String())
	}
	if _, err := os.Stat(histPDFPath); err != nil {
		t.Fatalf("PDF tidak boleh dihapus ketika delete gagal (active loan): %v", err)
	}

	// C. Kembalikan buku (status returned) -> DELETE tetap ditolak HTTP 409 (bukan 500), histori & PDF aman.
	if _, err := loanRepo.ReturnAtomic(loan.ID, user.ID, false); err != nil {
		t.Fatalf("ReturnAtomic gagal: %v", err)
	}
	reqReturned := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/books/%d", histBook.ID), nil)
	wReturned := httptest.NewRecorder()
	r.ServeHTTP(wReturned, reqReturned)
	if wReturned.Code != http.StatusConflict {
		t.Fatalf("delete buku dengan returned loan = %d, want 409 (%s)", wReturned.Code, wReturned.Body.String())
	}
	if _, err := os.Stat(histPDFPath); err != nil {
		t.Fatalf("PDF tidak boleh dihapus ketika delete gagal (returned loan): %v", err)
	}

	// D. Lapisan akhir Foreign Key: panggil BookRepository.Delete langsung -> terpetakan ke ErrBookHasLoans.
	if _, err := bookRepo.Delete(histBook.ID); !errors.Is(err, repository.ErrBookHasLoans) {
		t.Fatalf("direct Delete() dengan returned loan = %v, want ErrBookHasLoans", err)
	}

	var keptBook models.Book
	if err := db.First(&keptBook, histBook.ID).Error; err != nil {
		t.Fatalf("histBook seharusnya masih ada di database: %v", err)
	}
	var keptLoan models.Loan
	if err := db.First(&keptLoan, loan.ID).Error; err != nil || keptLoan.Status != models.LoanStatusReturned {
		t.Fatalf("riwayat loan returned harus tetap utuh: err=%v status=%s", err, keptLoan.Status)
	}

	// E. Konkurensi BorrowAtomic vs DeleteAtomic pada buku tanpa histori -> tidak deadlock/500 dan selalu konsisten.
	raceBook := createTestBook(t, db, "RaceDeleteBorrowBook", 1)
	raceUser := createTestUser(t, db, "pg_race_del")
	start := make(chan struct{})
	var wg sync.WaitGroup
	var borrowErr, deleteErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, borrowErr = loanRepo.BorrowAtomic(raceUser.ID, raceUser.Username, raceUser.FullName, raceBook.ID, 7, 5)
	}()
	go func() {
		defer wg.Done()
		<-start
		_, deleteErr = bookRepo.DeleteAtomic(raceBook.ID)
	}()
	close(start)
	wg.Wait()

	// Salah satu harus menang secara konsisten:
	// 1) Borrow menang -> borrowErr == nil && deleteErr == ErrBookHasLoans
	// 2) Delete menang -> deleteErr == nil && borrowErr == ErrBookNotFound
	borrowWon := borrowErr == nil && errors.Is(deleteErr, repository.ErrBookHasLoans)
	deleteWon := deleteErr == nil && errors.Is(borrowErr, repository.ErrBookNotFound)
	if !borrowWon && !deleteWon {
		t.Fatalf("hasil race BorrowAtomic vs DeleteAtomic tidak konsisten: borrowErr=%v deleteErr=%v", borrowErr, deleteErr)
	}
}

func TestPostgres_NotNullConstraints(t *testing.T) {
	db := openTestPostgres(t)

	// 1. Verifikasi metadata PostgreSQL: semua 6 kolom wajib is_nullable = 'NO'.
	expectedNotNull := [][2]string{
		{"books", "title"},
		{"books", "author"},
		{"loans", "status"},
		{"loans", "borrowed_at"},
		{"loans", "due_at"},
		{"users", "role"},
	}
	for _, target := range expectedNotNull {
		var isNullable string
		err := db.Raw(
			`SELECT is_nullable FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?`,
			target[0], target[1],
		).Scan(&isNullable).Error
		if err != nil || isNullable != "NO" {
			t.Fatalf("kolom %s.%s is_nullable=%q (err=%v), want 'NO'", target[0], target[1], isNullable, err)
		}
	}

	user := createTestUser(t, db, "pg_nn_user")
	book := createTestBook(t, db, "NotNullBook", 3)
	loanRepo := repository.NewLoanRepository(db)
	loan, err := loanRepo.BorrowAtomic(user.ID, user.Username, user.FullName, book.ID, 7, 5)
	if err != nil {
		t.Fatalf("BorrowAtomic gagal: %v", err)
	}

	now := time.Now()
	// 2. Uji INSERT NULL harus ditolak semua.
	if err := db.Exec(`INSERT INTO books (title, author, stock) VALUES (NULL, 'Author X', 1)`).Error; err == nil {
		t.Fatalf("INSERT books dengan title NULL seharusnya ditolak PostgreSQL")
	}
	if err := db.Exec(`INSERT INTO books (title, author, stock) VALUES ('Title X', NULL, 1)`).Error; err == nil {
		t.Fatalf("INSERT books dengan author NULL seharusnya ditolak PostgreSQL")
	}
	if err := db.Exec(`INSERT INTO loans (book_id, user_id, status, borrowed_at, due_at) VALUES (?, ?, NULL, ?, ?)`, book.ID, user.ID, now, now.Add(24*time.Hour)).Error; err == nil {
		t.Fatalf("INSERT loans dengan status NULL seharusnya ditolak PostgreSQL")
	}
	if err := db.Exec(`INSERT INTO loans (book_id, user_id, status, borrowed_at, due_at) VALUES (?, ?, 'returned', NULL, ?)`, book.ID, user.ID, now.Add(24*time.Hour)).Error; err == nil {
		t.Fatalf("INSERT loans dengan borrowed_at NULL seharusnya ditolak PostgreSQL")
	}
	if err := db.Exec(`INSERT INTO loans (book_id, user_id, status, borrowed_at, due_at) VALUES (?, ?, 'returned', ?, NULL)`, book.ID, user.ID, now).Error; err == nil {
		t.Fatalf("INSERT loans dengan due_at NULL seharusnya ditolak PostgreSQL")
	}
	if err := db.Exec(`INSERT INTO users (username, password, role, token_version) VALUES (?, 'pass', NULL, 1)`, fmt.Sprintf("nn_u_%d", now.UnixNano())).Error; err == nil {
		t.Fatalf("INSERT users dengan role NULL seharusnya ditolak PostgreSQL")
	}

	// 3. Uji UPDATE menjadi NULL harus ditolak semua.
	if err := db.Exec(`UPDATE books SET title = NULL WHERE id = ?`, book.ID).Error; err == nil {
		t.Fatalf("UPDATE books.title = NULL seharusnya ditolak")
	}
	if err := db.Exec(`UPDATE books SET author = NULL WHERE id = ?`, book.ID).Error; err == nil {
		t.Fatalf("UPDATE books.author = NULL seharusnya ditolak")
	}
	if err := db.Exec(`UPDATE loans SET status = NULL WHERE id = ?`, loan.ID).Error; err == nil {
		t.Fatalf("UPDATE loans.status = NULL seharusnya ditolak")
	}
	if err := db.Exec(`UPDATE loans SET borrowed_at = NULL WHERE id = ?`, loan.ID).Error; err == nil {
		t.Fatalf("UPDATE loans.borrowed_at = NULL seharusnya ditolak")
	}
	if err := db.Exec(`UPDATE loans SET due_at = NULL WHERE id = ?`, loan.ID).Error; err == nil {
		t.Fatalf("UPDATE loans.due_at = NULL seharusnya ditolak")
	}
	if err := db.Exec(`UPDATE users SET role = NULL WHERE id = ?`, user.ID).Error; err == nil {
		t.Fatalf("UPDATE users.role = NULL seharusnya ditolak")
	}
}

func TestPostgres_LoanStatusCheckConstraint(t *testing.T) {
	db := openTestPostgres(t)

	var chkCount int64
	if err := db.Raw(`
		SELECT COUNT(*) FROM pg_constraint
		WHERE conrelid = 'loans'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) ILIKE '%status%'
	`).Scan(&chkCount).Error; err != nil || chkCount == 0 {
		t.Fatalf("CHECK constraint untuk loans.status tidak ditemukan (count=%d err=%v)", chkCount, err)
	}

	user := createTestUser(t, db, "pg_chk_user")
	book := createTestBook(t, db, "CheckStatusBook", 5)
	now := time.Now()
	due := now.Add(7 * 24 * time.Hour)

	// Valid: returned
	var returnedID uint
	if err := db.Raw(
		`INSERT INTO loans (book_id, user_id, status, borrowed_at, due_at) VALUES (?, ?, 'returned', ?, ?) RETURNING id`,
		book.ID, user.ID, now, due,
	).Scan(&returnedID).Error; err != nil {
		t.Fatalf("INSERT status 'returned' seharusnya berhasil: %v", err)
	}

	// Valid: borrowed
	var borrowedID uint
	if err := db.Raw(
		`INSERT INTO loans (book_id, user_id, status, borrowed_at, due_at) VALUES (?, ?, 'borrowed', ?, ?) RETURNING id`,
		book.ID, user.ID, now, due,
	).Scan(&borrowedID).Error; err != nil {
		t.Fatalf("INSERT status 'borrowed' seharusnya berhasil: %v", err)
	}

	// Invalid values on INSERT & UPDATE must be rejected
	for _, bad := range []string{"overdue", "pending", "unknown", ""} {
		if err := db.Exec(
			`INSERT INTO loans (book_id, user_id, status, borrowed_at, due_at) VALUES (?, ?, ?, ?, ?)`,
			book.ID, user.ID, bad, now, due,
		).Error; err == nil {
			t.Fatalf("INSERT loans dengan status %q seharusnya ditolak CHECK constraint", bad)
		}
		if err := db.Exec(`UPDATE loans SET status = ? WHERE id = ?`, bad, returnedID).Error; err == nil {
			t.Fatalf("UPDATE loans menjadi status %q seharusnya ditolak CHECK constraint", bad)
		}
	}
	if err := db.Exec(`UPDATE loans SET status = NULL WHERE id = ?`, returnedID).Error; err == nil {
		t.Fatalf("UPDATE loans menjadi status NULL seharusnya ditolak")
	}
}

func TestPostgres_Migrations_FreshRepeatedLegacyAndUnsafeData(t *testing.T) {
	baseDB := openTestPostgres(t)
	suffix := time.Now().UnixNano()

	// A. Fresh DB + Repeated Migration pada schema terisolasi
	freshSchema := fmt.Sprintf("mig_fresh_%d", suffix)
	freshDB := openIsolatedSchemaPostgres(t, baseDB, freshSchema)

	if err := migrations.RunMigrationsWithError(freshDB); err != nil {
		t.Fatalf("fresh migration gagal: %v", err)
	}
	if err := migrations.RunMigrationsWithError(freshDB); err != nil {
		t.Fatalf("repeated migration gagal: %v", err)
	}

	var chkCount int64
	freshDB.Raw(`SELECT COUNT(*) FROM pg_constraint WHERE conrelid = 'loans'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) ILIKE '%status%'`).Scan(&chkCount)
	if chkCount != 1 {
		t.Fatalf("repeated migration seharusnya menghasilkan tepat 1 CHECK constraint status, got %d", chkCount)
	}
	var idxCount int64
	freshDB.Raw(`SELECT COUNT(*) FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'idx_loans_active_user_book'`).Scan(&idxCount)
	if idxCount != 1 {
		t.Fatalf("expected 1 idx_loans_active_user_book, got %d", idxCount)
	}

	// B. Existing Legacy DB Migration (role NULL di-backfill ke non-admin 'User', token_version=1, data terjaga)
	legacySchema := fmt.Sprintf("mig_legacy_%d", suffix)
	legacyDB := openIsolatedSchemaPostgres(t, baseDB, legacySchema)
	legacyInitSQL := `
		CREATE TABLE books (
			id BIGSERIAL PRIMARY KEY,
			title TEXT,
			author TEXT,
			isbn TEXT,
			publish_year BIGINT,
			stock BIGINT DEFAULT 0,
			created_at TIMESTAMPTZ
		);
		CREATE TABLE users (
			id BIGSERIAL PRIMARY KEY,
			username TEXT,
			password TEXT,
			full_name TEXT,
			role TEXT,
			created_at TIMESTAMPTZ
		);
		INSERT INTO books (title, author, isbn, publish_year, stock) VALUES ('Legacy Book', 'Legacy Author', '111', 2022, 5);
		INSERT INTO users (username, password, full_name, role) VALUES
			('legacy_admin', 'hash1', 'Legacy Admin', 'Admin'),
			('legacy_nullrole', 'hash2', 'Legacy NullRole', NULL),
			('legacy_emptyrole', 'hash3', 'Legacy EmptyRole', '');
	`
	if err := legacyDB.Exec(legacyInitSQL).Error; err != nil {
		t.Fatalf("gagal menyiapkan legacy schema: %v", err)
	}
	if err := migrations.RunMigrationsWithError(legacyDB); err != nil {
		t.Fatalf("migrasi legacy DB dengan data valid + role NULL gagal: %v", err)
	}

	var bookCount int64
	legacyDB.Table("books").Count(&bookCount)
	if bookCount != 1 {
		t.Fatalf("data buku legacy tidak terjaga: count=%d, want 1", bookCount)
	}
	var roleBackfilled string
	var tokVer int
	legacyDB.Raw(`SELECT role, token_version FROM users WHERE username = 'legacy_nullrole'`).Row().Scan(&roleBackfilled, &tokVer)
	if roleBackfilled != models.RoleUser || tokVer != 1 {
		t.Fatalf("backfill legacy_nullrole salah: role=%q token_version=%d, want %q & 1", roleBackfilled, tokVer, models.RoleUser)
	}
	var adminRole string
	legacyDB.Raw(`SELECT role FROM users WHERE username = 'legacy_admin'`).Scan(&adminRole)
	if adminRole != "Admin" {
		t.Fatalf("role legacy_admin berubah menjadi %q", adminRole)
	}

	// C. Migration failure pada data books.title NULL -> berhenti & data existing TIDAK dihapus
	badBookSchema := fmt.Sprintf("mig_badbook_%d", suffix)
	badBookDB := openIsolatedSchemaPostgres(t, baseDB, badBookSchema)
	if err := badBookDB.Exec(`
		CREATE TABLE books (id BIGSERIAL PRIMARY KEY, title TEXT, author TEXT, stock BIGINT DEFAULT 0);
		INSERT INTO books (title, author, stock) VALUES (NULL, 'Penulis Lama', 3);
	`).Error; err != nil {
		t.Fatalf("gagal setup schema badBook: %v", err)
	}
	err := migrations.RunMigrationsWithError(badBookDB)
	if !errors.Is(err, migrations.ErrUnsafeMigrationData) {
		t.Fatalf("migrasi books.title NULL seharusnya ditolak ErrUnsafeMigrationData, got: %v", err)
	}
	var preservedBooks int64
	badBookDB.Table("books").Count(&preservedBooks)
	if preservedBooks != 1 {
		t.Fatalf("migrasi gagal tidak boleh menghapus data existing, count=%d", preservedBooks)
	}

	// D. Migration failure pada loans dengan status invalid / due_at NULL -> berhenti & data utuh
	badLoanSchema := fmt.Sprintf("mig_badloan_%d", suffix)
	badLoanDB := openIsolatedSchemaPostgres(t, baseDB, badLoanSchema)
	if err := badLoanDB.Exec(`
		CREATE TABLE books (id BIGSERIAL PRIMARY KEY, title TEXT NOT NULL, author TEXT NOT NULL, stock BIGINT NOT NULL DEFAULT 0);
		CREATE TABLE users (id BIGSERIAL PRIMARY KEY, username TEXT NOT NULL, password TEXT NOT NULL, role TEXT NOT NULL);
		CREATE TABLE loans (id BIGSERIAL PRIMARY KEY, book_id BIGINT NOT NULL, user_id BIGINT NOT NULL, status TEXT, borrowed_at TIMESTAMPTZ, due_at TIMESTAMPTZ);
		INSERT INTO books (title, author, stock) VALUES ('Safe', 'Safe', 1);
		INSERT INTO users (username, password, role) VALUES ('u1', 'p1', 'User');
		INSERT INTO loans (book_id, user_id, status, borrowed_at, due_at) VALUES (1, 1, 'pending', NOW(), NULL);
	`).Error; err != nil {
		t.Fatalf("gagal setup schema badLoan: %v", err)
	}
	err = migrations.RunMigrationsWithError(badLoanDB)
	if !errors.Is(err, migrations.ErrUnsafeMigrationData) {
		t.Fatalf("migrasi loans invalid/NULL seharusnya ditolak ErrUnsafeMigrationData, got: %v", err)
	}
	var preservedLoans int64
	badLoanDB.Table("loans").Count(&preservedLoans)
	if preservedLoans != 1 {
		t.Fatalf("migrasi loans gagal tidak boleh menghapus data existing, count=%d", preservedLoans)
	}
}

func TestPostgres_AdminSeedPolicy_ReleaseVsDevAndBootstrap(t *testing.T) {
	baseDB := openTestPostgres(t)
	suffix := time.Now().UnixNano()

	// 1. Release mode tanpa SEED_ADMIN_* -> TIDAK boleh membuat akun Admin default 'admin'/'admin123'.
	relSchema := fmt.Sprintf("seed_rel_%d", suffix)
	relDB := openIsolatedSchemaPostgres(t, baseDB, relSchema)
	t.Setenv("GIN_MODE", "release")
	t.Setenv("SEED_ADMIN_USERNAME", "")
	t.Setenv("SEED_ADMIN_PASSWORD", "")

	if err := migrations.RunMigrationsWithError(relDB); err != nil {
		t.Fatalf("migrasi release tanpa bootstrap gagal: %v", err)
	}
	var relUserCount int64
	relDB.Model(&models.User{}).Count(&relUserCount)
	if relUserCount != 0 {
		t.Fatalf("GIN_MODE=release tidak boleh membuat akun seed default otomatis, got %d users", relUserCount)
	}

	// 2. Bootstrap Admin harus menolak password lemah / bawaan dan menerima password kuat.
	if err := migrations.BootstrapAdmin(relDB, "admin_prod", "admin123", "Prod Admin"); err == nil {
		t.Fatalf("BootstrapAdmin seharusnya menolak password lemah 'admin123'")
	}
	if err := migrations.BootstrapAdmin(relDB, "admin_prod", "P@sswordKuatProduksi#2026", "Prod Admin"); err != nil {
		t.Fatalf("BootstrapAdmin dengan password kuat gagal: %v", err)
	}
	var bootstrapped models.User
	if err := relDB.Where("username = ?", "admin_prod").First(&bootstrapped).Error; err != nil {
		t.Fatalf("akun bootstrap admin_prod tidak ditemukan: %v", err)
	}
	if bootstrapped.Role != models.RoleAdmin || bootstrapped.Password == "P@sswordKuatProduksi#2026" {
		t.Fatalf("bootstrap admin invalid: role=%s", bootstrapped.Role)
	}
	// Memanggil bootstrap lagi untuk username yang sama tidak boleh menimpa akun existing.
	if err := migrations.BootstrapAdmin(relDB, "admin_prod", "P@sswordBaruLain#2026", "Prod Admin 2"); err == nil {
		t.Fatalf("BootstrapAdmin tidak boleh menimpa akun existing")
	}

	// 3. Development mode tetap men-seed akun dev (admin & lyson) pada DB terisolasi.
	devSchema := fmt.Sprintf("seed_dev_%d", suffix)
	devDB := openIsolatedSchemaPostgres(t, baseDB, devSchema)
	t.Setenv("GIN_MODE", "debug")
	if err := migrations.RunMigrationsWithError(devDB); err != nil {
		t.Fatalf("migrasi dev gagal: %v", err)
	}
	var devUserCount int64
	devDB.Model(&models.User{}).Count(&devUserCount)
	if devUserCount != 2 {
		t.Fatalf("mode development seharusnya membuat 2 akun contoh, got %d", devUserCount)
	}

	// 4. RunSchemaMigrations hanya memigrasi skema & constraint tanpa melakukan user seeding (termasuk di mode debug).
	schemaOnly := fmt.Sprintf("seed_schema_only_%d", suffix)
	schemaOnlyDB := openIsolatedSchemaPostgres(t, baseDB, schemaOnly)
	if err := migrations.RunSchemaMigrations(schemaOnlyDB); err != nil {
		t.Fatalf("RunSchemaMigrations gagal: %v", err)
	}
	var schemaOnlyUsers int64
	schemaOnlyDB.Model(&models.User{}).Count(&schemaOnlyUsers)
	if schemaOnlyUsers != 0 {
		t.Fatalf("RunSchemaMigrations tidak boleh membuat akun seed otomatis, got %d", schemaOnlyUsers)
	}
}
