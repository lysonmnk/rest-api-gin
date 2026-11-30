package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/lysonmnk/rest-api-gin/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrUserNotFound        = errors.New("pengguna tidak ditemukan")
	ErrBookNotFound        = errors.New("buku tidak ditemukan")
	ErrBookOutOfStock      = errors.New("stok buku sedang habis untuk dipinjam")
	ErrAlreadyBorrowed     = errors.New("anda sudah meminjam buku ini dan belum mengembalikannya")
	ErrBorrowLimitReached  = errors.New("batas maksimal pinjaman aktif telah tercapai")
	ErrLoanNotFound        = errors.New("data peminjaman tidak ditemukan")
	ErrLoanForbidden       = errors.New("akses ditolak: anda tidak berhak mengembalikan pinjaman user lain")
	ErrLoanAlreadyReturned = errors.New("buku ini sudah dikembalikan sebelumnya")
)

// LoanRepository mendefinisikan kontrak operasi database untuk sirkulasi peminjaman buku.
type LoanRepository interface {
	FindAll() ([]models.Loan, error)
	FindByUserID(userID uint) ([]models.Loan, error)
	FindFiltered(userID *uint, filter models.LoanFilter) ([]models.Loan, int64, error)
	FindByID(id uint) (*models.Loan, error)
	Create(loan *models.Loan) error
	Update(loan *models.Loan) error
	HasActiveLoanForBook(bookID uint) (bool, error)
	HasAnyLoanForBook(bookID uint) (bool, error)
	BorrowAtomic(userID uint, username, borrower string, bookID uint, days, maxActive int) (*models.Loan, error)
	ReturnAtomic(loanID, actorUserID uint, isAdmin bool) (*models.Loan, error)
}

type loanRepository struct {
	db *gorm.DB
}

// NewLoanRepository membuat instance baru LoanRepository.
func NewLoanRepository(db *gorm.DB) LoanRepository {
	return &loanRepository{db: db}
}

func hydrateLoans(loans []models.Loan) []models.Loan {
	if loans == nil {
		return make([]models.Loan, 0)
	}
	now := time.Now()
	for i := range loans {
		loans[i].ComputeDerived(now)
	}
	return loans
}

func (r *loanRepository) FindAll() ([]models.Loan, error) {
	loans, _, err := r.FindFiltered(nil, models.LoanFilter{})
	return loans, err
}

func (r *loanRepository) FindByUserID(userID uint) ([]models.Loan, error) {
	loans, _, err := r.FindFiltered(&userID, models.LoanFilter{})
	return loans, err
}

func (r *loanRepository) FindFiltered(userID *uint, filter models.LoanFilter) ([]models.Loan, int64, error) {
	var loans []models.Loan
	var total int64
	query := r.db.Model(&models.Loan{})

	if userID != nil {
		query = query.Where("user_id = ?", *userID)
	}
	switch strings.ToLower(strings.TrimSpace(filter.Status)) {
	case models.LoanStatusBorrowed:
		query = query.Where("status = ?", models.LoanStatusBorrowed)
	case models.LoanStatusReturned:
		query = query.Where("status = ?", models.LoanStatusReturned)
	case "overdue":
		query = query.Where("status = ? AND due_at < ?", models.LoanStatusBorrowed, time.Now())
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	query = query.Order("id desc")
	if filter.Limit > 0 {
		page := filter.Page
		if page < 1 {
			page = 1
		}
		query = query.Offset((page - 1) * filter.Limit).Limit(filter.Limit)
	}

	if err := query.Find(&loans).Error; err != nil {
		return nil, 0, err
	}
	return hydrateLoans(loans), total, nil
}

func (r *loanRepository) FindByID(id uint) (*models.Loan, error) {
	var loan models.Loan
	if err := r.db.First(&loan, id).Error; err != nil {
		return nil, err
	}
	loan.ComputeDerived(time.Now())
	return &loan, nil
}

func (r *loanRepository) Create(loan *models.Loan) error {
	return r.db.Create(loan).Error
}

func (r *loanRepository) Update(loan *models.Loan) error {
	return r.db.Save(loan).Error
}

func (r *loanRepository) HasActiveLoanForBook(bookID uint) (bool, error) {
	var count int64
	err := r.db.Model(&models.Loan{}).
		Where("book_id = ? AND status = ?", bookID, models.LoanStatusBorrowed).
		Count(&count).Error
	return count > 0, err
}

// HasAnyLoanForBook memeriksa apakah buku pernah atau sedang memiliki transaksi peminjaman.
func (r *loanRepository) HasAnyLoanForBook(bookID uint) (bool, error) {
	var count int64
	err := r.db.Model(&models.Loan{}).
		Where("book_id = ?", bookID).
		Count(&count).Error
	return count > 0, err
}

// BorrowAtomic menjalankan peminjaman secara atomik dengan urutan lock kanonik: User -> Book -> Loan.
func (r *loanRepository) BorrowAtomic(userID uint, username, borrower string, bookID uint, days, maxActive int) (*models.Loan, error) {
	var created models.Loan
	err := r.db.Transaction(func(tx *gorm.DB) error {
		// 1. Kunci baris User (SELECT ... FOR UPDATE) agar kuota maksimal pinjaman aman dari concurrent requests.
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrUserNotFound
			}
			return err
		}

		// Hitung ulang pinjaman aktif setelah memperoleh row lock User.
		if maxActive > 0 {
			var activeCount int64
			if err := tx.Model(&models.Loan{}).
				Where("user_id = ? AND status = ?", userID, models.LoanStatusBorrowed).
				Count(&activeCount).Error; err != nil {
				return err
			}
			if int(activeCount) >= maxActive {
				return ErrBorrowLimitReached
			}
		}

		var dupCount int64
		if err := tx.Model(&models.Loan{}).
			Where("user_id = ? AND book_id = ? AND status = ?", userID, bookID, models.LoanStatusBorrowed).
			Count(&dupCount).Error; err != nil {
			return err
		}
		if dupCount > 0 {
			return ErrAlreadyBorrowed
		}

		// 2. Kunci baris Book (SELECT ... FOR UPDATE) sebelum pengurangan stok atomik.
		var book models.Book
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&book, bookID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrBookNotFound
			}
			return err
		}
		if book.Stock <= 0 {
			return ErrBookOutOfStock
		}

		dec := tx.Model(&models.Book{}).
			Where("id = ? AND stock > 0", bookID).
			Update("stock", gorm.Expr("stock - 1"))
		if dec.Error != nil {
			return dec.Error
		}
		if dec.RowsAffected == 0 {
			return ErrBookOutOfStock
		}

		// 3. Sisipkan record Loan dalam transaksi yang sama.
		now := time.Now()
		created = models.Loan{
			BookID:     book.ID,
			BookTitle:  book.Title,
			BookAuthor: book.Author,
			UserID:     userID,
			Username:   username,
			Borrower:   borrower,
			Status:     models.LoanStatusBorrowed,
			BorrowedAt: now,
			DueAt:      now.AddDate(0, 0, days),
		}
		if err := tx.Create(&created).Error; err != nil {
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return ErrAlreadyBorrowed
			}
			return err
		}
		created.ComputeDerived(now)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &created, nil
}

// ReturnAtomic menyelesaikan pengembalian buku dengan urutan lock kanonik yang sama: User -> Book -> Loan.
func (r *loanRepository) ReturnAtomic(loanID, actorUserID uint, isAdmin bool) (*models.Loan, error) {
	// Baca awal non-locking guna mengetahui UserID dan BookID untuk urutan penguncian konsisten.
	var preview models.Loan
	if err := r.db.Select("id", "user_id", "book_id").First(&preview, loanID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrLoanNotFound
		}
		return nil, err
	}

	var loan models.Loan
	err := r.db.Transaction(func(tx *gorm.DB) error {
		// 1. Kunci baris User terlebih dahulu agar searah dengan BorrowAtomic.
		var borrower models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&borrower, preview.UserID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrUserNotFound
			}
			return err
		}

		// 2. Kunci baris Book kedua.
		var book models.Book
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&book, preview.BookID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrBookNotFound
			}
			return err
		}

		// 3. Kunci baris Loan ketiga lalu validasi ulang kondisi terbaru setelah menunggu lock.
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&loan, loanID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrLoanNotFound
			}
			return err
		}
		if loan.UserID != preview.UserID || loan.BookID != preview.BookID {
			return errors.New("relasi pinjaman berubah selama menunggu lock transaksi")
		}
		if loan.UserID != actorUserID && !isAdmin {
			return ErrLoanForbidden
		}
		if loan.Status != models.LoanStatusBorrowed {
			return ErrLoanAlreadyReturned
		}

		now := time.Now()
		res := tx.Model(&models.Loan{}).
			Where("id = ? AND status = ?", loanID, models.LoanStatusBorrowed).
			Updates(map[string]any{
				"status":      models.LoanStatusReturned,
				"returned_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrLoanAlreadyReturned
		}

		// Pastikan Error DAN RowsAffected diperiksa saat mengembalikan stok agar tidak ada sukses palsu.
		inc := tx.Model(&models.Book{}).
			Where("id = ?", loan.BookID).
			Update("stock", gorm.Expr("stock + 1"))
		if inc.Error != nil {
			return inc.Error
		}
		if inc.RowsAffected == 0 {
			return ErrBookNotFound
		}

		loan.Status = models.LoanStatusReturned
		loan.ReturnedAt = &now
		loan.ComputeDerived(now)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &loan, nil
}
