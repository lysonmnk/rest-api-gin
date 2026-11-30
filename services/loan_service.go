package services

import (
	"errors"

	"github.com/lysonmnk/rest-api-gin/models"
	"github.com/lysonmnk/rest-api-gin/repository"
)

const MaxActiveLoansPerUser = 5

var ErrLoanServiceUnavailable = errors.New("layanan peminjaman belum tersedia")

type LoanService struct {
	loanRepo repository.LoanRepository
}

func NewLoanService(loanRepo repository.LoanRepository) *LoanService {
	return &LoanService{loanRepo: loanRepo}
}

func (s *LoanService) ListLoans(actorUserID uint, isAdmin bool, filter models.LoanFilter) ([]models.Loan, int64, error) {
	if s.loanRepo == nil {
		return []models.Loan{}, 0, nil
	}
	if isAdmin {
		return s.loanRepo.FindFiltered(nil, filter)
	}
	return s.loanRepo.FindFiltered(&actorUserID, filter)
}

func (s *LoanService) BorrowBook(userID uint, username, borrower string, bookID uint, days int) (*models.Loan, error) {
	if s.loanRepo == nil {
		return nil, ErrLoanServiceUnavailable
	}
	if days <= 0 {
		days = 7
	} else if days > 30 {
		days = 30
	}
	return s.loanRepo.BorrowAtomic(userID, username, borrower, bookID, days, MaxActiveLoansPerUser)
}

func (s 	*LoanService) ReturnBook(loanID, actorUserID uint, isAdmin bool) (*models.Loan, error) {
	if s.loanRepo == nil {
		return nil, ErrLoanServiceUnavailable
	}
	return s.loanRepo.ReturnAtomic(loanID, actorUserID, isAdmin)
}
