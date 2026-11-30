package handlers

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/lysonmnk/rest-api-gin/middleware"
	"github.com/lysonmnk/rest-api-gin/models"
	"github.com/lysonmnk/rest-api-gin/repository"
	"github.com/lysonmnk/rest-api-gin/services"
	"gorm.io/gorm"
)

const maxMultipartSlack = 64 << 10

type BookHandler struct {
	bookSvc  *services.BookService
	userRepo repository.UserRepository
}

// NewBookHandler membuat instance BookHandler berbasis BookService (dengan UserRepository opsional untuk validasi SSR).
func NewBookHandler(bookSvc *services.BookService, userRepo ...repository.UserRepository) *BookHandler {
	var ur repository.UserRepository
	if len(userRepo) > 0 {
		ur = userRepo[0]
	}
	return &BookHandler{bookSvc: bookSvc, userRepo: ur}
}

func bindBook(c *gin.Context) (models.Book, bool) {
	var input models.Book
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Body JSON tidak valid: field title dan author wajib diisi",
		})
		return models.Book{}, false
	}

	input.Title = strings.TrimSpace(input.Title)
	input.Author = strings.TrimSpace(input.Author)
	input.Category = strings.TrimSpace(input.Category)
	input.Description = strings.TrimSpace(input.Description)
	input.ISBN = strings.TrimSpace(input.ISBN)
	if input.Category == "" {
		input.Category = "Umum"
	}

	if input.Title == "" || input.Author == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "title dan author tidak boleh kosong",
		})
		return models.Book{}, false
	}
	if len(input.Title) > 200 || len(input.Author) > 150 || len(input.Category) > 80 || len(input.ISBN) > 40 || len(input.Description) > 2000 {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Panjang teks melebihi batas yang diizinkan",
		})
		return models.Book{}, false
	}
	if input.Stock < 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "stock tidak boleh negatif",
		})
		return models.Book{}, false
	}
	if input.PublishYear != 0 && (input.PublishYear < 1900 || input.PublishYear > 2100) {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "publish_year harus antara 1900 dan 2100",
		})
		return models.Book{}, false
	}
	return input, true
}

func bookFilterFromQuery(c *gin.Context) models.BookFilter {
	page, limit := parsePagination(c)
	search := strings.TrimSpace(c.Query("q"))
	if len(search) > 120 {
		search = search[:120]
	}
	return models.BookFilter{
		Author:         strings.TrimSpace(c.Query("author")),
		Search:         search,
		Category:       strings.TrimSpace(c.Query("category")),
		Sort:           strings.TrimSpace(c.Query("sort")),
		BookmarkedOnly: c.Query("bookmarked") == "true",
		LowStockOnly:   c.Query("low_stock") == "true",
		Page:           page,
		Limit:          limit,
	}
}

func sanitizeCSVCell(v string) string {
	if v == "" {
		return v
	}
	switch v[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + v
	default:
		return v
	}
}

// GetBooks mengembalikan daftar buku dengan filter dan paginasi opsional (?page=&limit=).
func (h *BookHandler) GetBooks(c *gin.Context) {
	filter := bookFilterFromQuery(c)
	books, total, err := h.bookSvc.ListBooks(filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  "error",
			"message": "Gagal mengambil data buku",
		})
		return
	}

	resp := gin.H{
		"status": "success",
		"count":  len(books),
		"total":  total,
		"data":   books,
	}
	if filter.Limit > 0 {
		resp["page"] = filter.Page
		resp["limit"] = filter.Limit
	}
	c.JSON(http.StatusOK, resp)
}

// GetStats mengembalikan ringkasan metrik koleksi buku dan distribusi kategori dari agregasi SQL.
func (h *BookHandler) GetStats(c *gin.Context) {
	stats, err := h.bookSvc.GetStats()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  "error",
			"message": "Gagal menghitung statistik koleksi",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"data":   stats,
	})
}

// ExportBooksCSV mengekspor katalog buku ke berkas CSV yang aman dari formula injection.
func (h *BookHandler) ExportBooksCSV(c *gin.Context) {
	filter := bookFilterFromQuery(c)
	filter.Page = 0
	filter.Limit = 0
	books, _, err := h.bookSvc.ListBooks(filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  "error",
			"message": "Gagal mengekspor data buku",
		})
		return
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write([]string{"ID", "Judul", "Penulis", "Kategori", "ISBN", "Tahun", "Stok", "Bookmark"}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Gagal menyusun header CSV"})
		return
	}
	for _, b := range books {
		cat := strings.TrimSpace(b.Category)
		if cat == "" {
			cat = "Umum"
		}
		bookmarkLabel := "Tidak"
		if b.IsBookmarked {
			bookmarkLabel = "Ya"
		}
		if err := w.Write([]string{
			strconv.FormatUint(uint64(b.ID), 10),
			sanitizeCSVCell(b.Title),
			sanitizeCSVCell(b.Author),
			sanitizeCSVCell(cat),
			sanitizeCSVCell(b.ISBN),
			strconv.Itoa(b.PublishYear),
			strconv.Itoa(b.Stock),
			bookmarkLabel,
		}); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Gagal menyusun baris CSV"})
			return
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  "error",
			"message": "Gagal menyusun berkas CSV",
		})
		return
	}

	c.Header("Content-Disposition", `attachment; filename="gin-books-katalog.csv"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}

// GetBookByID mengambil detail satu buku berdasarkan ID.
func (h *BookHandler) GetBookByID(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}

	book, err := h.bookSvc.GetBook(id)
	if err != nil {
		respondBookLookupError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"data":   book,
	})
}

// CreateBook menambahkan data buku baru.
func (h *BookHandler) CreateBook(c *gin.Context) {
	input, ok := bindBook(c)
	if !ok {
		return
	}

	if err := h.bookSvc.CreateBook(&input); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  "error",
			"message": "Gagal menyimpan buku",
		})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"status": "success",
		"data":   input,
	})
}

// UpdateBook memperbarui metadata buku secara selektif.
func (h *BookHandler) UpdateBook(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}

	input, ok := bindBook(c)
	if !ok {
		return
	}

	book, err := h.bookSvc.UpdateBook(id, &input)
	if err != nil {
		respondBookLookupError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"data":   book,
	})
}

// ToggleBookmark membalik status bookmark buku secara atomik.
func (h *BookHandler) ToggleBookmark(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}

	book, err := h.bookSvc.ToggleBookmark(id)
	if err != nil {
		respondBookLookupError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"data":   book,
	})
}

// AdjustStock mengubah stok buku secara atomik tanpa mengizinkan stok negatif.
func (h *BookHandler) AdjustStock(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}

	var input models.StockDeltaInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Body JSON tidak valid: field delta harus berupa angka",
		})
		return
	}

	book, err := h.bookSvc.AdjustStock(id, input.Delta)
	if err != nil {
		if errors.Is(err, repository.ErrInsufficientStock) {
			c.JSON(http.StatusBadRequest, gin.H{
				"status":  "error",
				"message": err.Error(),
			})
			return
		}
		respondBookLookupError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"data":   book,
	})
}

// UploadBookPDF mengunggah file PDF melalui streaming tanpa buffering penuh ke RAM.
func (h *BookHandler) UploadBookPDF(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, services.MaxPDFSizeBytes+maxMultipartSlack)
	fileHeader, err := c.FormFile("pdf")
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{
				"status":  "error",
				"message": "Ukuran file PDF maksimal 15 MB",
			})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "File PDF tidak ditemukan pada field 'pdf'",
		})
		return
	}

	if fileHeader.Size > services.MaxPDFSizeBytes {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Ukuran file PDF maksimal 15 MB",
		})
		return
	}

	src, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Gagal membaca file PDF yang diunggah",
		})
		return
	}
	defer src.Close()

	book, err := h.bookSvc.SavePDFStream(id, fileHeader.Filename, src)
	if err != nil {
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			respondBookLookupError(c, err)
		case errors.Is(err, services.ErrInvalidPDFHeader), errors.Is(err, services.ErrPDFTooLarge):
			c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Gagal menyimpan file PDF"})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"data":   book,
	})
}

// GetBookPDF menyajikan atau mengunduh file PDF milik buku.
func (h *BookHandler) GetBookPDF(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}

	fullPath, displayName, err := h.bookSvc.ResolvePDF(id)
	if err != nil {
		if errors.Is(err, services.ErrPDFNotAttached) || errors.Is(err, services.ErrPDFFileMissing) {
			c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": err.Error()})
			return
		}
		respondBookLookupError(c, err)
		return
	}

	disposition := "inline"
	dl := strings.ToLower(strings.TrimSpace(c.Query("download")))
	if dl == "1" || dl == "true" {
		disposition = "attachment"
	}

	c.Header("Content-Disposition", fmt.Sprintf(`%s; filename="%s"; filename*=UTF-8''%s`, disposition, displayName, url.PathEscape(displayName)))
	c.Header("Content-Type", "application/pdf")
	c.Header("X-Content-Type-Options", "nosniff")
	c.File(fullPath)
}

// DeleteBookPDF menghapus lampiran file PDF milik buku.
func (h *BookHandler) DeleteBookPDF(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}

	book, err := h.bookSvc.DeletePDF(id)
	if err != nil {
		respondBookLookupError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"data":   book,
	})
}

// DeleteBook menghapus buku berdasarkan ID jika tidak sedang dipinjam aktif.
func (h *BookHandler) DeleteBook(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}

	rowsAffected, err := h.bookSvc.DeleteBook(id)
	if err != nil {
		if errors.Is(err, services.ErrBookHasLoans) || errors.Is(err, services.ErrBookHasActiveLoans) || errors.Is(err, repository.ErrBookHasLoans) {
			c.JSON(http.StatusConflict, gin.H{"status": "error", "message": err.Error()})
			return
		}
		if errors.Is(err, gorm.ErrForeignKeyViolated) {
			c.JSON(http.StatusConflict, gin.H{"status": "error", "message": services.ErrBookHasLoans.Error()})
			return
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			respondBookLookupError(c, err)
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Gagal menghapus buku"})
		return
	}
	if rowsAffected == 0 {
		respondBookLookupError(c, gorm.ErrRecordNotFound)
		return
	}

	c.Status(http.StatusNoContent)
}

// ShowBooksPage merender tampilan books.html hanya jika sesi/token tervalidasi terhadap database.
func (h *BookHandler) ShowBooksPage(c *gin.Context) {
	user, cleanup, _, err := middleware.AuthenticateRequest(c, h.userRepo, false)
	clearAuthCookies(c, cleanup)
	if err != nil || user == nil {
		c.Redirect(http.StatusFound, "/login")
		return
	}
	c.File("templates/books.html")
}
