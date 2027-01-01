# Pharmacy POS Distribution Packages

This directory contains build scripts and distribution packages for the Pharmacy POS application.

## Build Process

The build process creates cross-platform binaries for:
- Windows (64-bit)
- macOS (64-bit) 
- Linux (64-bit)

### Prerequisites
- Go 1.26 or higher
- Git
- Standard build tools

### Building
Run the build script:
```bash
./build.sh
```

This will create distribution packages in the `build/` directory.

## Distribution Packages

Each package includes:
- Main application binary
- Icon file (Icon.png)
- Reset password tool (resetpw)
- README and documentation files

## Versioning

The version is automatically extracted from the source code. Current version: 1.0.1

## Installation

### Windows
1. Extract the zip file
2. Run pharmacy-pos-win64.exe to start the application

### macOS
1. Extract the tar.gz file
2. Make the binary executable: `chmod +x pharmacy-pos-macos`
3. Run the application

### Linux
1. Extract the tar.gz file
2. Make the binary executable: `chmod +x pharmacy-pos-linux`
3. Run the application

## Support

For support, please visit our GitHub repository or contact support@pharmacypos.com