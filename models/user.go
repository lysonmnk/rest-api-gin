package models

import "time"

const (
	RoleAdmin  = "Admin"
	RoleMember = "Mahasiswa"
	RoleUser   = "User"
)

// User merepresentasikan data akun pengguna di database.
type User struct {
	ID           uint      `json:"id" gorm:"primaryKey;autoIncrement"`
	Username     string    `json:"username" gorm:"uniqueIndex;not null"`
	Password     string    `json:"-" gorm:"not null"` // Disembunyikan dari serialisasi JSON
	FullName     string    `json:"full_name"`
	Role         string    `json:"role" gorm:"not null"`
	TokenVersion int       `json:"-" gorm:"not null;default:1"`
	CardHandle   string    `json:"card_handle"`
	CardRole     string    `json:"card_role"`
	CardOrg      string    `json:"card_org"`
	CardMotto    string    `json:"card_motto"`
	AvatarData   string    `json:"avatar_data" gorm:"type:text"`
	CreatedAt    time.Time `json:"created_at" gorm:"autoCreateTime"`
}

// ProfileUpdateInput merepresentasikan pembaruan identitas kartu profil pengguna.
type ProfileUpdateInput struct {
	FullName   string `json:"full_name"`
	CardHandle string `json:"card_handle"`
	CardRole   string `json:"card_role"`
	CardOrg    string `json:"card_org"`
	CardMotto  string `json:"card_motto"`
	AvatarData string `json:"avatar_data"`
}

// LoginInput merepresentasikan data body saat request login.
type LoginInput struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

// RegisterInput merepresentasikan data body saat registrasi akun baru.
type RegisterInput struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
	FullName string `json:"full_name"`
}
