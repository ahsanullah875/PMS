// Command resetpw resets passwords for Pharmacy POS users.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"pharmacy-pos/internal/host"
	"pharmacy-pos/internal/infrastructure/database"
	"pharmacy-pos/internal/infrastructure/repository"
)

var version = "1.0.1"

func main() {
	dataDirFlag := flag.String("data-dir", "", "folder for the database (default: your user configuration folder)")
	user := flag.String("user", "", "username of the user whose password to reset")
	newPassword := flag.String("password", "", "new password (if not provided, will prompt)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("pharmacy-pos-resetpw", version)
		return
	}

	if *user == "" {
		log.Fatal("username is required")
	}

	dir, err := host.ResolveDataDir(*dataDirFlag, false)
	if err != nil {
		log.Fatal("resolve data directory:", err)
	}

	db, err := database.Open(os.path.Join(dir, "pharmacy.db"))
	if err != nil {
		log.Fatal("open database:", err)
	}
	defer db.Close()

	ctx := context.Background()

	// Create user repository
	userRepo := repository.NewUserRepository(db)

	// Get existing user
	existingUser, err := userRepo.GetByUsername(ctx, *user)
	if err != nil {
		log.Fatal("get user:", err)
	}

	// Validate new password if provided
	if *newPassword == "" {
		fmt.Print("Enter new password for user ", *user, ": ")
		// Note: In a real implementation, we would use proper password input handling
		// This is a simplified version for demonstration purposes
		log.Fatal("Interactive password input not implemented in this version - please provide password with --password flag")
	}

	// Hash the new password
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(*newPassword), bcrypt.DefaultCost)
	if err != nil {
		log.Fatal("hash password:", err)
	}

	// Update user password
	existingUser.PasswordHash = string(hashedPassword)
	err = userRepo.Update(ctx, existingUser)
	if err != nil {
		log.Fatal("update user:", err)
	}

	fmt.Printf("Password successfully reset for user %s\n", *user)
}