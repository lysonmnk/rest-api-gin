package services

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lysonmnk/rest-api-gin/models"
	"github.com/lysonmnk/rest-api-gin/repository"
)

const (
	DefaultPDFDir   = "uploads/pdfs"
	MaxPDFSizeBytes = 15 << 20 // 15 MB
)

var (
	ErrBookHasActiveLoans = errors.New("buku sedang dipinjam dan tidak dapat dihapus")
	ErrBookHasLoans       = repository.ErrBookHasLoans
	ErrInvalidPDFHeader   = errors.New("file harus berupa dokumen PDF yang valid")
	ErrPDFTooLarge        = errors.New("ukuran file PDF maksimal 15 MB")
	ErrPDFNotAttached     = errors.New("buku ini belum memiliki file PDF")
	ErrPDFFileMissing     = errors.New("file PDF tidak ditemukan di server")
)

type BookService struct {
	bookRepo repository.BookRepository
	loanRepo repository.LoanRepository
	pdfDir   string
}

func NewBookService(bookRepo repository.BookRepository, loanRepo repository.LoanRepository, pdfDir string) *BookService {
	dir := strings.TrimSpace(pdfDir)
	if dir == "" {
		dir = DefaultPDFDir
	}
	return &BookService{bookRepo: bookRepo, loanRepo: loanRepo, pdfDir: dir}
}

func SanitizePDFName(raw string) string {
	normalized := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	base := filepath.Base(normalized)
	base = strings.NewReplacer("\"", "", "\r", "", "\n", "").Replace(base)
	if base == "" || base == "." || base == ".." || base == "/" {
		return "dokumen-buku.pdf"
	}
	if !strings.HasSuffix(strings.ToLower(base), ".pdf") {
		base += ".pdf"
	}
	return base
}

func (s *BookService) removePDFFile(storedName string) {
	if strings.TrimSpace(storedName) == "" {
		return
	}
	target := filepath.Join(s.pdfDir, filepath.Base(storedName))
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("Peringatan: gagal menghapus berkas PDF %s: %v", target, err)
	}
}

func (s *BookService) ListBooks(filter models.BookFilter) ([]models.Book, int64, error) {
	return s.bookRepo.FindAllPaged(filter)
}

func (s *BookService) GetStats() (*models.BookStats, error) {
	return s.bookRepo.GetStats()
}

func (s *BookService) GetBook(id uint) (*models.Book, error) {
	return s.bookRepo.FindByID(id)
}

func (s *BookService) CreateBook(input *models.Book) error {
	input.PdfName = ""
	input.PdfSize = 0
	input.PdfFile = ""
	return s.bookRepo.Create(input)
}

func (s *BookService) UpdateBook(id uint, input *models.Book) (*models.Book, error) {
	return s.bookRepo.UpdateMetadata(id, input)
}

func (s *BookService) ToggleBookmark(id uint) (*models.Book, error) {
	return s.bookRepo.ToggleBookmark(id)
}

func (s *BookService) AdjustStock(id uint, delta int) (*models.Book, error) {
	return s.bookRepo.AdjustStock(id, delta)
}

func (s *BookService) DeleteBook(id uint) (int64, error) {
	if s.loanRepo != nil {
		hasLoans, err := s.loanRepo.HasAnyLoanForBook(id)
		if err != nil {
			return 0, err
		}
		if hasLoans {
			return 0, ErrBookHasLoans
		}
	}

	deleted, err := s.bookRepo.DeleteAtomic(id)
	if err != nil {
		if errors.Is(err, repository.ErrBookHasLoans) {
			return 0, ErrBookHasLoans
		}
		return 0, err
	}
	if deleted != nil && deleted.PdfFile != "" {
		s.removePDFFile(deleted.PdfFile)
	}
	return 1, nil
}

// SavePDFStream memvalidasi magic bytes %PDF- dan menyalin stream langsung ke disk tanpa buffer 15 MB di RAM.
func (s *BookService) SavePDFStream(id uint, rawFilename string, src io.Reader) (*models.Book, error) {
	book, err := s.bookRepo.FindByID(id)
	if err != nil {
		return nil, err
	}

	var head [5]byte
	n, err := io.ReadFull(src, head[:])
	if err != nil || n < 5 || !bytes.Equal(head[:5], []byte("%PDF-")) {
		return nil, ErrInvalidPDFHeader
	}

	if err := os.MkdirAll(s.pdfDir, 0o750); err != nil {
		return nil, err
	}

	tmp, err := os.CreateTemp(s.pdfDir, "upload_*.tmp")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	cleanupTmp := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}

	limited := io.MultiReader(bytes.NewReader(head[:n]), io.LimitReader(src, MaxPDFSizeBytes+1-int64(n)))
	written, err := io.Copy(tmp, limited)
	if err != nil {
		cleanupTmp()
		return nil, err
	}
	if written > MaxPDFSizeBytes {
		cleanupTmp()
		return nil, ErrPDFTooLarge
	}
	if err := tmp.Chmod(0o640); err != nil {
		log.Printf("Peringatan chmod temp PDF: %v", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}

	storedName := fmt.Sprintf("book_%d_%d.pdf", book.ID, time.Now().UnixNano())
	destPath := filepath.Join(s.pdfDir, storedName)
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}

	oldFile := book.PdfFile
	updated, err := s.bookRepo.UpdatePDF(book.ID, SanitizePDFName(rawFilename), written, storedName)
	if err != nil {
		_ = os.Remove(destPath)
		return nil, err
	}

	if oldFile != "" && oldFile != storedName {
		s.removePDFFile(oldFile)
	}
	return updated, nil
}

func (s *BookService) ResolvePDF(id uint) (string, string, error) {
	book, err := s.bookRepo.FindByID(id)
	if err != nil {
		return "", "", err
	}
	if strings.TrimSpace(book.PdfFile) == "" {
		return "", "", ErrPDFNotAttached
	}
	fullPath := filepath.Join(s.pdfDir, filepath.Base(book.PdfFile))
	if _, err := os.Stat(fullPath); err != nil {
		return "", "", ErrPDFFileMissing
	}
	return fullPath, SanitizePDFName(book.PdfName), nil
}

func (s *BookService) DeletePDF(id uint) (*models.Book, error) {
	book, err := s.bookRepo.FindByID(id)
	if err != nil {
		return nil, err
	}
	oldFile := book.PdfFile
	updated, err := s.bookRepo.UpdatePDF(id, "", 0, "")
	if err != nil {
		return nil, err
	}
	s.removePDFFile(oldFile)
	return updated, nil
}
