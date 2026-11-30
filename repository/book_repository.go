package repository

import (
	"errors"
	"sort"
	"strings"

	"github.com/lysonmnk/rest-api-gin/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrInsufficientStock = errors.New("stok akhir tidak boleh negatif")
	ErrBookHasLoans      = errors.New("buku memiliki riwayat peminjaman dan tidak dapat dihapus")
)

func isForeignKeyOrRestrictViolation(err error) bool {
	if errors.Is(err, gorm.ErrForeignKeyViolated) {
		return true
	}
	var sqlStateErr interface{ SQLState() string }
	if errors.As(err, &sqlStateErr) {
		code := sqlStateErr.SQLState()
		if code == "23503" || code == "23001" {
			return true
		}
	}
	return false
}

// BookRepository mendefinisikan kontrak operasi database untuk entitas Book.
type BookRepository interface {
	FindAll(filter models.BookFilter) ([]models.Book, error)
	FindAllPaged(filter models.BookFilter) ([]models.Book, int64, error)
	GetStats() (*models.BookStats, error)
	FindByID(id uint) (*models.Book, error)
	Create(book *models.Book) error
	Update(book *models.Book) error
	UpdateMetadata(id uint, input *models.Book) (*models.Book, error)
	ToggleBookmark(id uint) (*models.Book, error)
	AdjustStock(id uint, delta int) (*models.Book, error)
	UpdatePDF(id uint, pdfName string, pdfSize int64, pdfFile string) (*models.Book, error)
	Delete(id uint) (int64, error)
	DeleteAtomic(id uint) (*models.Book, error)
}

type bookRepository struct {
	db *gorm.DB
}

// NewBookRepository membuat instance baru BookRepository.
func NewBookRepository(db *gorm.DB) BookRepository {
	return &bookRepository{db: db}
}

var allowedSortOrders = map[string]string{
	"stock_asc":  "stock asc, id asc",
	"stock_desc": "stock desc, id asc",
	"title":      "LOWER(title) asc, id asc",
	"newest":     "publish_year desc, id desc",
}

func (r *bookRepository) applyFilters(filter models.BookFilter) *gorm.DB {
	query := r.db.Model(&models.Book{})
	if author := strings.TrimSpace(filter.Author); author != "" {
		query = query.Where("LOWER(author) = LOWER(?)", author)
	}
	if category := strings.TrimSpace(filter.Category); category != "" {
		query = query.Where("LOWER(category) = LOWER(?)", category)
	}
	if filter.BookmarkedOnly {
		query = query.Where("is_bookmarked = ?", true)
	}
	if filter.LowStockOnly {
		query = query.Where("stock <= ?", 5)
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		pattern := "%" + search + "%"
		query = query.Where(
			"(LOWER(title) LIKE LOWER(?) OR LOWER(author) LIKE LOWER(?) OR LOWER(category) LIKE LOWER(?) OR LOWER(isbn) LIKE LOWER(?) OR LOWER(description) LIKE LOWER(?))",
			pattern, pattern, pattern, pattern, pattern,
		)
	}
	return query
}

// FindAll mengambil seluruh daftar buku yang cocok dengan filter.
func (r *bookRepository) FindAll(filter models.BookFilter) ([]models.Book, error) {
	filter.Page = 0
	filter.Limit = 0
	books, _, err := r.FindAllPaged(filter)
	return books, err
}

// FindAllPaged mengambil daftar buku dengan filter, pengurutan, dan paginasi opsional.
func (r *bookRepository) FindAllPaged(filter models.BookFilter) ([]models.Book, int64, error) {
	var books []models.Book
	var total int64
	query := r.applyFilters(filter)

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	orderClause, ok := allowedSortOrders[strings.TrimSpace(filter.Sort)]
	if !ok {
		orderClause = "id asc"
	}
	query = query.Order(orderClause)
	if filter.Limit > 0 {
		page := filter.Page
		if page < 1 {
			page = 1
		}
		query = query.Offset((page - 1) * filter.Limit).Limit(filter.Limit)
	}

	if err := query.Find(&books).Error; err != nil {
		return nil, 0, err
	}
	if books == nil {
		books = make([]models.Book, 0)
	}
	return books, total, nil
}

// GetStats menghitung statistik koleksi langsung di SQL tanpa memuat semua baris ke Go.
func (r *bookRepository) GetStats() (*models.BookStats, error) {
	var agg struct {
		TotalBooks      int
		TotalStock      int
		BookmarkedCount int
		LowStockCount   int
	}
	if err := r.db.Model(&models.Book{}).
		Select("COUNT(*) AS total_books, COALESCE(SUM(stock), 0) AS total_stock, COALESCE(SUM(CASE WHEN is_bookmarked THEN 1 ELSE 0 END), 0) AS bookmarked_count, COALESCE(SUM(CASE WHEN stock <= 5 THEN 1 ELSE 0 END), 0) AS low_stock_count").
		Scan(&agg).Error; err != nil {
		return nil, err
	}

	var cats []models.CategoryStat
	if err := r.db.Model(&models.Book{}).
		Select("CASE WHEN TRIM(category) = '' THEN 'Umum' ELSE TRIM(category) END AS name, COUNT(*) AS count").
		Group("name").
		Scan(&cats).Error; err != nil {
		return nil, err
	}
	if cats == nil {
		cats = make([]models.CategoryStat, 0)
	}
	sort.Slice(cats, func(i, j int) bool {
		if cats[i].Count != cats[j].Count {
			return cats[i].Count > cats[j].Count
		}
		return cats[i].Name < cats[j].Name
	})

	return &models.BookStats{
		TotalBooks:      agg.TotalBooks,
		TotalStock:      agg.TotalStock,
		BookmarkedCount: agg.BookmarkedCount,
		LowStockCount:   agg.LowStockCount,
		Categories:      cats,
	}, nil
}

// FindByID mencari satu buku berdasarkan ID.
func (r *bookRepository) FindByID(id uint) (*models.Book, error) {
	var book models.Book
	if err := r.db.First(&book, id).Error; err != nil {
		return nil, err
	}
	return &book, nil
}

// Create menyimpan buku baru.
func (r *bookRepository) Create(book *models.Book) error {
	book.ID = 0
	return r.db.Create(book).Error
}

// Update menyimpan entitas buku.
func (r *bookRepository) Update(book *models.Book) error {
	return r.db.Save(book).Error
}

// UpdateMetadata memperbarui kolom metadata buku secara selektif tanpa menimpa bookmark atau lampiran PDF.
func (r *bookRepository) UpdateMetadata(id uint, input *models.Book) (*models.Book, error) {
	res := r.db.Model(&models.Book{}).Where("id = ?", id).Updates(map[string]any{
		"title":        input.Title,
		"author":       input.Author,
		"category":     input.Category,
		"description":  input.Description,
		"isbn":         input.ISBN,
		"publish_year": input.PublishYear,
		"stock":        input.Stock,
	})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return r.FindByID(id)
}

// ToggleBookmark membalik status bookmark buku secara atomik di dalam transaksi.
func (r *bookRepository) ToggleBookmark(id uint) (*models.Book, error) {
	var updated models.Book
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&updated, id).Error; err != nil {
			return err
		}
		next := !updated.IsBookmarked
		if err := tx.Model(&models.Book{}).Where("id = ?", id).Update("is_bookmarked", next).Error; err != nil {
			return err
		}
		updated.IsBookmarked = next
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// AdjustStock mengubah stok buku secara atomik agar aman dari race condition.
func (r *bookRepository) AdjustStock(id uint, delta int) (*models.Book, error) {
	var updated models.Book
	err := r.db.Transaction(func(tx *gorm.DB) error {
		q := tx.Model(&models.Book{}).Where("id = ?", id)
		if delta < 0 {
			q = q.Where("stock + ? >= 0", delta)
		}
		res := q.Update("stock", gorm.Expr("stock + ?", delta))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var count int64
			if err := tx.Model(&models.Book{}).Where("id = ?", id).Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				return gorm.ErrRecordNotFound
			}
			return ErrInsufficientStock
		}
		return tx.First(&updated, id).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// UpdatePDF memperbarui metadata lampiran PDF buku secara selektif.
func (r *bookRepository) UpdatePDF(id uint, pdfName string, pdfSize int64, pdfFile string) (*models.Book, error) {
	res := r.db.Model(&models.Book{}).Where("id = ?", id).Updates(map[string]any{
		"pdf_name": pdfName,
		"pdf_size": pdfSize,
		"pdf_file": pdfFile,
	})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return r.FindByID(id)
}

// Delete menghapus buku dan mengembalikan jumlah baris yang terpengaruh.
func (r *bookRepository) Delete(id uint) (int64, error) {
	res := r.db.Delete(&models.Book{}, id)
	if res.Error != nil {
		if isForeignKeyOrRestrictViolation(res.Error) {
			return 0, ErrBookHasLoans
		}
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

// DeleteAtomic mengunci baris buku, memverifikasi tidak ada riwayat loan apa pun, lalu menghapus buku secara atomik.
// Urutan lock tetap aman terhadap BorrowAtomic/ReturnAtomic karena hanya mengunci Book (tidak mengunci User).
func (r *bookRepository) DeleteAtomic(id uint) (*models.Book, error) {
	var deleted models.Book
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&deleted, id).Error; err != nil {
			return err
		}

		var loanCount int64
		if err := tx.Model(&models.Loan{}).Where("book_id = ?", id).Count(&loanCount).Error; err != nil {
			return err
		}
		if loanCount > 0 {
			return ErrBookHasLoans
		}

		res := tx.Delete(&models.Book{}, id)
		if res.Error != nil {
			if isForeignKeyOrRestrictViolation(res.Error) {
				return ErrBookHasLoans
			}
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &deleted, nil
}
