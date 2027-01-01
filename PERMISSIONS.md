# Pharmacy POS System Permissions

This document describes the role-based access control system implemented in the pharmacy POS application.

## User Roles

The system implements three user roles with distinct permission levels:

1. **Admin** - Full access to all features
2. **Pharmacist** - Most operational features including inventory and customer management
3. **Cashier** - Limited to sales operations and cash management

## Permission Structure

Permissions are organized as follows:

### Core Permissions:
- `medicines.view` - View medicines
- `medicines.manage` - Manage medicines (add, edit, delete)
- `inventory.view` - View inventory
- `inventory.manage` - Manage inventory (adjustments, quarantine release, recalls)
- `suppliers.manage` - Manage suppliers
- `purchases.manage` - Manage purchases
- `sales.create` - Create sales
- `sales.view_own` - View own sales
- `sales.view_all` - View all sales
- `returns.process` - Process returns
- `reports.view` - View reports
- `users.manage` - Manage users
- `settings.manage` - Manage settings
- `backup.manage` - Manage backup/restore
- `audit.view` - View audit logs
- `customers.view` - View customers
- `customers.manage` - Manage customers
- `customers.payments` - Process customer payments
- `expenses.manage` - Manage expenses
- `cash.manage` - Manage cash drawer

## Role Permissions Mapping

### Admin (Full Access)
```
medicines.view, medicines.manage, inventory.view, inventory.manage,
suppliers.manage, purchases.manage, sales.create, sales.view_own,
sales.view_all, returns.process, reports.view, users.manage,
settings.manage, backup.manage, audit.view, customers.view,
customers.manage, customers.payments, expenses.manage, cash.manage
```

### Pharmacist
```
medicines.view, medicines.manage, inventory.view, inventory.manage,
suppliers.manage, purchases.manage, sales.create, sales.view_own,
sales.view_all, returns.process, reports.view, customers.view,
customers.manage, customers.payments, cash.manage
```

### Cashier (Limited Access)
```
medicines.view, inventory.view, sales.create, sales.view_own,
customers.view, customers.payments, cash.manage
```

## Implementation Details

### Authentication & Authorization Flow:
1. Users login with username/password
2. Session token is generated and stored
3. Each API endpoint validates the session token
4. Permission checks are performed using `authorize()` method
5. UI filters navigation based on user role permissions

### Security Measures:
- Password hashing with bcrypt
- Session timeout handling
- Token-based authentication
- Role-based access control at multiple layers (API, application, UI)
- Password validation policies (minimum 8 characters, letter + digit required)

### Protection Layers:
1. **HTTP API Layer**: All endpoints check permissions via `authorize()` method
2. **Application Layer**: Business logic enforces permissions  
3. **UI Layer**: Navigation menu items filtered by role permissions
4. **Session Management**: Token validation with timeout handling

The system ensures appropriate access control for a pharmacy environment, preventing unauthorized access to sensitive operations while providing necessary functionality for each user role.