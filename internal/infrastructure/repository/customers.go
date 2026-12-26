package repository

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

const customerSelect = `SELECT c.id, c.name, c.phone, c.address, c.notes, c.credit_limit, c.active,
	c.created_at, c.updated_at,
	COALESCE((SELECT SUM(s.due_amount) FROM sales s WHERE s.customer_id = c.id AND s.status <> 'cancelled'), 0),
	(SELECT MAX(s.created_at) FROM sales s WHERE s.customer_id = c.id),
	COALESCE((SELECT COUNT(*) FROM sales s WHERE s.customer_id = c.id), 0),
	(SELECT MAX(p.created_at) FROM customer_payments p WHERE p.customer_id = c.id)
	FROM customers c`

func scanCustomer(r interface{ Scan(...any) error }) (domain.Customer, error) {
	var c domain.Customer
	var active int
	var created, updated string
	var lastSale, lastPayment sql.NullString
	var outstanding int64
	err := r.Scan(&c.ID, &c.Name, &c.Phone, &c.Address, &c.Notes, &c.CreditLimit, &active,
		&created, &updated, &outstanding, &lastSale, &c.SalesCount, &lastPayment)
	c.Active = active == 1
	c.CreatedAt, c.UpdatedAt = parseTS(created), parseTS(updated)
	c.Outstanding = money.Money(outstanding)
	c.LastSaleAt, c.LastPaymentAt = parseNullTS(lastSale), parseNullTS(lastPayment)
	return c, err
}

func InsertCustomer(ctx context.Context, q DBTX, c *domain.Customer, now time.Time) error {
	res, err := q.ExecContext(ctx, `INSERT INTO customers (name, phone, address, notes, credit_limit, active, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?)`, c.Name, c.Phone, c.Address, c.Notes, int64(c.CreditLimit), b2i(c.Active), ts(now), ts(now))
	if err != nil {
		return mapErr(err, "create customer")
	}
	c.ID, _ = res.LastInsertId()
	c.CreatedAt, c.UpdatedAt = now, now
	return nil
}

func UpdateCustomer(ctx context.Context, q DBTX, c domain.Customer, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE customers SET name=?, phone=?, address=?, notes=?, credit_limit=?, active=?, updated_at=?
		WHERE id=?`, c.Name, c.Phone, c.Address, c.Notes, int64(c.CreditLimit), b2i(c.Active), ts(now), c.ID)
	return affected(res, err, "update customer")
}

func GetCustomer(ctx context.Context, q DBTX, id int64) (domain.Customer, error) {
	c, err := scanCustomer(q.QueryRowContext(ctx, customerSelect+` WHERE c.id = ?`, id))
	return c, mapErr(err, "customer")
}

func ListCustomers(ctx context.Context, q DBTX, search string, includeInactive bool) ([]domain.Customer, error) {
	query := customerSelect + ` WHERE 1=1`
	var args []any
	if s := strings.TrimSpace(search); s != "" {
		p := likePattern(s)
		query += ` AND (c.name LIKE ? ESCAPE '\' OR c.phone LIKE ? ESCAPE '\')`
		args = append(args, p, p)
	}
	if !includeInactive {
		query += ` AND c.active = 1`
	}
	query += ` ORDER BY c.name COLLATE NOCASE`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapErr(err, "list customers")
	}
	defer rows.Close()
	var out []domain.Customer
	for rows.Next() {
		c, err := scanCustomer(rows)
		if err != nil {
			return nil, mapErr(err, "list customers")
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CustomerOutstanding is the unpaid balance across all of a customer's sales.
func CustomerOutstanding(ctx context.Context, q DBTX, customerID int64) (money.Money, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(due_amount), 0) FROM sales
		WHERE customer_id = ? AND status <> 'cancelled'`, customerID).Scan(&n)
	return money.Money(n), mapErr(err, "customer balance")
}

// ListOutstandingSales returns the customer's unpaid sales, oldest first, so a
// payment can be allocated to the oldest debt first.
func ListOutstandingSales(ctx context.Context, q DBTX, customerID int64) ([]domain.Sale, error) {
	rows, err := q.QueryContext(ctx, saleSelect+` WHERE s.customer_id = ? AND s.due_amount > 0
		AND s.status <> 'cancelled' ORDER BY s.created_at, s.id`, customerID)
	if err != nil {
		return nil, mapErr(err, "customer sales")
	}
	defer rows.Close()
	var out []domain.Sale
	for rows.Next() {
		s, err := scanSale(rows)
		if err != nil {
			return nil, mapErr(err, "customer sales")
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func InsertCustomerPayment(ctx context.Context, q DBTX, p *domain.CustomerPayment, now time.Time) error {
	res, err := q.ExecContext(ctx, `INSERT INTO customer_payments (customer_id, amount, method, reference, notes, cash_session_id, created_by, created_at)
		VALUES (?,?,?,?,?,?,?,?)`, p.CustomerID, int64(p.Amount), string(p.Method), p.Reference, p.Notes, nullID(p.CashSessionID), p.CreatedBy, ts(now))
	if err != nil {
		return mapErr(err, "save customer payment")
	}
	p.ID, _ = res.LastInsertId()
	p.CreatedAt = now
	return nil
}

func InsertCustomerAllocation(ctx context.Context, q DBTX, paymentID, saleID int64, amount money.Money) error {
	_, err := q.ExecContext(ctx, `INSERT INTO customer_payment_allocations (payment_id, sale_id, amount) VALUES (?,?,?)`,
		paymentID, saleID, int64(amount))
	return mapErr(err, "allocate customer payment")
}

func ListCustomerPayments(ctx context.Context, q DBTX, customerID int64, limit int) ([]domain.CustomerPayment, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := q.QueryContext(ctx, `SELECT id, customer_id, amount, method, reference, notes,
		COALESCE(cash_session_id, 0), created_by, created_at
		FROM customer_payments WHERE customer_id = ? ORDER BY id DESC LIMIT ?`, customerID, limit)
	if err != nil {
		return nil, mapErr(err, "list customer payments")
	}
	defer rows.Close()
	var out []domain.CustomerPayment
	for rows.Next() {
		var p domain.CustomerPayment
		var method, created string
		var amount int64
		if err := rows.Scan(&p.ID, &p.CustomerID, &amount, &method, &p.Reference, &p.Notes,
			&p.CashSessionID, &p.CreatedBy, &created); err != nil {
			return nil, mapErr(err, "list customer payments")
		}
		p.Amount, p.Method, p.CreatedAt = money.Money(amount), domain.PaymentMethod(method), parseTS(created)
		out = append(out, p)
	}
	return out, rows.Err()
}

// CustomerSales returns the customer's sales newest first (headers only).
func CustomerSales(ctx context.Context, q DBTX, customerID int64, limit int) ([]domain.Sale, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := q.QueryContext(ctx, saleSelect+` WHERE s.customer_id = ? ORDER BY s.id DESC LIMIT ?`, customerID, limit)
	if err != nil {
		return nil, mapErr(err, "customer sales")
	}
	defer rows.Close()
	var out []domain.Sale
	for rows.Next() {
		s, err := scanSale(rows)
		if err != nil {
			return nil, mapErr(err, "customer sales")
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SumCustomerPayments totals account payments received in [from, to).
func SumCustomerPayments(ctx context.Context, q DBTX, from, to time.Time) (money.Money, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0) FROM customer_payments
		WHERE created_at >= ? AND created_at < ?`, ts(from), ts(to)).Scan(&n)
	return money.Money(n), mapErr(err, "customer payments")
}

// CountCustomers counts active customer accounts.
func CountCustomers(ctx context.Context, q DBTX) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM customers WHERE active = 1`).Scan(&n)
	return n, mapErr(err, "count customers")
}
