package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/lysonmnk/rest-api-gin/middleware"
	"github.com/lysonmnk/rest-api-gin/models"
	"github.com/lysonmnk/rest-api-gin/repository"
	"github.com/lysonmnk/rest-api-gin/services"
)

type LoanHandler struct {
	loanSvc *services.LoanService
}

// NewLoanHandler membuat instance LoanHandler berbasis LoanService.
func NewLoanHandler(loanSvc *services.LoanService) *LoanHandler {
	return &LoanHandler{loanSvc: loanSvc}
}

func contextUserID(c *gin.Context) uint {
	val, exists := c.Get("userID")
	if !exists {
		return 0
	}
	switch v := val.(type) {
	case uint:
		return v
	case int:
		if v > 0 {
			return uint(v)
		}
	case int64:
		if v > 0 {
			return uint(v)
		}
	case float64:
		if v > 0 {
			return uint(v)
		}
	}
	return 0
}

// GetLoans menampilkan daftar pinjaman dengan filter status dan paginasi opsional.
func (h *LoanHandler) GetLoans(c *gin.Context) {
	page, limit := parsePagination(c)
	filter := models.LoanFilter{
		Status: c.Query("status"),
		Page:   page,
		Limit:  limit,
	}

	loans, total, err := h.loanSvc.ListLoans(contextUserID(c), middleware.IsAdminRole(c.GetString("role")), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Gagal mengambil data peminjaman"})
		return
	}

	resp := gin.H{
		"status": "success",
		"count":  len(loans),
		"total":  total,
		"data":   loans,
	}
	if filter.Limit > 0 {
		resp["page"] = filter.Page
		resp["limit"] = filter.Limit
	}
	c.JSON(http.StatusOK, resp)
}

// BorrowBook mencatat peminjaman buku secara atomik di database.
func (h *LoanHandler) BorrowBook(c *gin.Context) {
	var input models.BorrowInput
	if err := c.ShouldBindJSON(&input); err != nil || input.BookID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "ID buku wajib diisi untuk meminjam"})
		return
	}

	borrower := c.GetString("fullName")
	if borrower == "" {
		borrower = c.GetString("username")
	}

	loan, err := h.loanSvc.BorrowBook(contextUserID(c), c.GetString("username"), borrower, input.BookID, input.Days)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrLoanServiceUnavailable):
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": err.Error()})
		case errors.Is(err, repository.ErrUserNotFound), errors.Is(err, repository.ErrBookNotFound):
			c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": err.Error()})
		case errors.Is(err, repository.ErrBookOutOfStock),
			errors.Is(err, repository.ErrAlreadyBorrowed),
			errors.Is(err, repository.ErrBorrowLimitReached):
			c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Gagal mencatat transaksi peminjaman"})
		}
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"status": "success",
		"data":   loan,
	})
}

// ReturnBook menyelesaikan pengembalian buku dan mengembalikan stok secara atomik.
func (h *LoanHandler) ReturnBook(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}

	loan, err := h.loanSvc.ReturnBook(id, contextUserID(c), middleware.IsAdminRole(c.GetString("role")))
	if err != nil {
		switch {
		case errors.Is(err, services.ErrLoanServiceUnavailable):
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": err.Error()})
		case errors.Is(err, repository.ErrLoanNotFound), errors.Is(err, repository.ErrBookNotFound), errors.Is(err, repository.ErrUserNotFound):
			c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": err.Error()})
		case errors.Is(err, repository.ErrLoanForbidden):
			c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": err.Error()})
		case errors.Is(err, repository.ErrLoanAlreadyReturned):
			c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Gagal memperbarui status pengembalian"})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"data":   loan,
	})
}
