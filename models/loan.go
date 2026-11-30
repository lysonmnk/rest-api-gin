package models

import "time"

const (
	LoanStatusBorrowed = "borrowed"
	LoanStatusReturned = "returned"
)

// Loan merepresentasikan transaksi peminjaman dan pengembalian buku.
type Loan struct {
	ID         uint       `json:"id" gorm:"primaryKey;autoIncrement"`
	BookID     uint       `json:"book_id" gorm:"not null;index"`
	Book       Book       `json:"-" gorm:"constraint:OnUpdate:CASCADE,OnDelete:RESTRICT;"`
	BookTitle  string     `json:"book_title"`
	BookAuthor string     `json:"book_author"`
	UserID     uint       `json:"user_id" gorm:"not null;index"`
	User       User       `json:"-" gorm:"constraint:OnUpdate:CASCADE,OnDelete:RESTRICT;"`
	Username   string     `json:"username"`
	Borrower   string     `json:"borrower"`
	Status     string     `json:"status" gorm:"not null;default:'borrowed';index;check:status IN ('borrowed', 'returned')"`
	BorrowedAt time.Time  `json:"borrowed_at" gorm:"not null"`
	DueAt      time.Time  `json:"due_at" gorm:"not null"`
	ReturnedAt *time.Time `json:"returned_at"`
	IsOverdue  bool       `json:"is_overdue" gorm:"-"`
}

// ComputeDerived menghitung flag keterlambatan secara dinamis tanpa mengubah DB.
func (l *Loan) ComputeDerived(now time.Time) {
	l.IsOverdue = l.Status == LoanStatusBorrowed && !l.DueAt.IsZero() && now.After(l.DueAt)
}

// BorrowInput merepresentasikan payload saat user meminjam buku.
type BorrowInput struct {
	BookID uint `json:"book_id" binding:"required"`
	Days   int  `json:"days"`
}

// LoanFilter menampung filter status dan pagination daftar pinjaman.
type LoanFilter struct {
	Status string
	Page   int
	Limit  int
}
