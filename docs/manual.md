# Pharmacy POS User Manual

## Table of Contents
1. [Getting Started](#getting-started)
2. [User Accounts and Roles](#user-accounts-and-roles)
3. [Dashboard](#dashboard)
4. [Point of Sale (POS)](#point-of-sale-pos)
5. [Inventory Management](#inventory-management)
6. [Customers](#customers)
7. [Reports](#reports)
8. [Settings](#settings)
9. [Backup and Restore](#backup-and-restore)
10. [Troubleshooting](#troubleshooting)

## Getting Started

### First-Time Setup
1. Launch Pharmacy POS application
2. If no database exists, you'll be prompted to create an administrator account:
   - Username: Choose a unique identifier (3-30 characters)
   - Full Name: Your full name
   - Password: Minimum 8 characters with at least one letter and digit
3. Configure your pharmacy information:
   - Pharmacy Name
   - Address details
   - Currency settings
4. Complete setup wizard

### Logging In
1. Enter username and password on login screen
2. Click "Log in" or press Enter
3. You'll be directed to the main dashboard

## User Accounts and Roles

Pharmacy POS supports three user roles with different permissions:

### Admin
- Full access to all system features
- User management (create, edit, delete users)
- System settings configuration
- Backup and restore operations
- Financial reports and audit logs

### Pharmacist
- Inventory management
- Customer management
- Purchase order creation
- Sales reporting
- Supplier management

### Cashier
- Process sales transactions
- View inventory levels
- Customer payment processing
- Cash drawer management

## Dashboard

The dashboard provides an overview of current operations:

### Key Metrics
- Today's sales total
- Current inventory levels
- Recent transactions
- Low stock alerts
- Upcoming expirations

### Quick Actions
- New sale (F1 or Ctrl+N)
- View sales history
- Check inventory
- Process returns

## Point of Sale (POS)

### Starting a New Sale
1. Navigate to "Point of Sale" in the sidebar
2. Click "New sale" (Ctrl+N) or press F1
3. Enter customer information if applicable
4. Add items using search or barcode scanner

### Adding Items
1. Search for medicine by name, code, or category
2. Select item from search results
3. Enter quantity
4. Adjust discount if needed

### Payment Processing
Supported payment methods:
- Cash
- Credit/Debit card
- Check
- Electronic transfers
- Customer account payments

### Completing Sale
1. Review cart and totals
2. Apply any discounts
3. Select payment method
4. Enter payment amount
5. Click "Complete sale"

## Inventory Management

### Adding New Medicines
1. Navigate to "Medicines" section
2. Click "Add new medicine"
3. Fill in details:
   - Medicine name
   - Generic name
   - Manufacturer
   - Category
   - Unit of measure
   - Cost price
   - Selling price
   - Reorder level
4. Save record

### Stock Adjustments
1. Navigate to "Inventory" section
2. Find medicine by search or filter
3. Click "Adjust stock"
4. Enter new quantity and reason for adjustment
5. Save changes

### Batch Management
- Automatic FIFO (First In, First Out) expiry tracking
- Expiry date warnings
- Batch number tracking

## Customers

### Adding New Customers
1. Navigate to "Customers" section
2. Click "Add customer"
3. Enter customer details:
   - Full name
   - Contact information
   - Address
   - Preferred payment method
4. Save record

### Customer Profiles
- Payment history
- Purchase history
- Loyalty points (if enabled)
- Notes and preferences

## Reports

### Types of Reports
- Daily sales summary
- Weekly/monthly sales reports
- Inventory reports
- Customer transaction history
- Profit and loss statements
- Audit logs

### Generating Reports
1. Navigate to "Reports" section
2. Select report type
3. Set date range
4. Choose format (PDF, CSV, or screen view)
5. Generate report

## Settings

### Pharmacy Information
- Edit pharmacy name and address
- Configure currency and tax settings
- Set default payment methods
- Configure notification preferences

### User Management
1. Navigate to "Users" section
2. View existing users
3. Add new user:
   - Assign username and full name
   - Set role (Admin, Pharmacist, Cashier)
   - Create password
4. Edit or delete existing users

### System Configuration
- Backup settings
- Security preferences
- Display settings
- Import/export options

## Backup and Restore

### Automatic Backups
- Daily backups are created automatically
- Backup files stored in the application data directory
- Retention policy: 30 days of backups

### Manual Backup
1. Navigate to "Backup & Restore" section
2. Click "Create backup"
3. Choose backup location
4. Confirm backup creation

### Restoring Data
1. Navigate to "Backup & Restore" section
2. Select backup file
3. Click "Restore"
4. Confirm restoration (this will overwrite current data)

## Troubleshooting

### Common Issues

#### Login Problems
- **Issue**: Can't log in with valid credentials
- **Solution**: Check password requirements and try resetting password via command line tool

#### Slow Performance
- **Issue**: Application runs slowly
- **Solution**: 
  - Close unnecessary applications
  - Check available disk space
  - Restart application

#### Data Corruption
- **Issue**: Database errors or missing data
- **Solution**: 
  - Use backup to restore data
  - Contact support if issue persists

### Contact Support
For persistent issues, please contact:
- Email: support@pharmacypos.com
- Include error messages and steps to reproduce