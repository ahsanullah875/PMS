#!/bin/bash

# Build script for Pharmacy POS
# This script builds the application for different platforms

set -e  # Exit on any error

echo "Building Pharmacy POS..."

# Create build directory
BUILD_DIR="build"
rm -rf "$BUILD_DIR"
mkdir -p "$BUILD_DIR"

# Get version from main.go
VERSION=$(grep -E 'var version = ' cmd/pharmacy-pos/main.go | cut -d'"' -f2)
echo "Version: $VERSION"

# Build for different platforms
echo "Building for Windows (64-bit)..."
GOOS=windows GOARCH=amd64 go build -o "$BUILD_DIR/pharmacy-pos-win64.exe" ./cmd/pharmacy-pos

echo "Building for macOS (64-bit)..."
GOOS=darwin GOARCH=amd64 go build -o "$BUILD_DIR/pharmacy-pos-macos" ./cmd/pharmacy-pos

echo "Building for Linux (64-bit)..."
GOOS=linux GOARCH=amd64 go build -o "$BUILD_DIR/pharmacy-pos-linux" ./cmd/pharmacy-pos

echo "Building for Windows API (64-bit)..."
GOOS=windows GOARCH=amd64 go build -o "$BUILD_DIR/pharmacy-pos-api-win64.exe" ./cmd/pharmacy-pos-api

echo "Building for macOS API (64-bit)..."
GOOS=darwin GOARCH=amd64 go build -o "$BUILD_DIR/pharmacy-pos-api-macos" ./cmd/pharmacy-pos-api

echo "Building for Linux API (64-bit)..."
GOOS=linux GOARCH=amd64 go build -o "$BUILD_DIR/pharmacy-pos-api-linux" ./cmd/pharmacy-pos-api

# Create distribution packages
echo "Creating distribution packages..."

# Create zip for Windows
cd "$BUILD_DIR"
zip -r "pharmacy-pos-win64-$VERSION.zip" "pharmacy-pos-win64.exe" "Icon.png" "resetpw.exe"

# Create tar.gz for macOS/Linux
tar -czf "pharmacy-pos-macos-$VERSION.tar.gz" "pharmacy-pos-macos" "Icon.png" "resetpw"
tar -czf "pharmacy-pos-linux-$VERSION.tar.gz" "pharmacy-pos-linux" "Icon.png" "resetpw"

echo "Build completed successfully!"
echo "Files created in $BUILD_DIR/"
ls -la "$BUILD_DIR/"