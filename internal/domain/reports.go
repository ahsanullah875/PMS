package domain

import "pharmacy-pos/internal/money"

// DailySalesRow is one calendar day of activity. Sales are counted on the date
// of the sale; refunds are counted on the date the refund was given. This is
// what a cashier expects from a daily cash-up: money taken and money paid out
// on the same day, even when they belong to different sales.
type DailySalesRow struct {
	Date       string // YYYY-MM-DD, local time
	SalesCount int64
	Subtotal   money.Money
	Discount   money.Money
	Tax        money.Money
	Total      money.Money // what customers were charged that day
	Refunds    money.Money // refunds paid out that day
	Net        money.Money // Total - Refunds
}

// MedicineSalesRow summarises one medicine over a period.
type MedicineSalesRow struct {
	MedicineID     int64
	Name           string
	Strength       string
	UnitsSold      int64
	UnitsReturned  int64
	GrossRevenue   money.Money // sum of line totals at selling price (before sale-level discount/tax)
	CostOfNetUnits money.Money // recorded cost of units that were sold and not returned
}

// StockRow is the stock position of one medicine.
type StockRow struct {
	MedicineID       int64
	Name             string
	Strength         string
	DosageForm       string
	StockUnit        string
	ReorderThreshold int64
	SellableQty      int64 // available and not expired
	QuarantineQty    int64
	ExpiredQty       int64
	RecalledQty      int64
	ValueAtCost      money.Money // every unit on hand x recorded purchase cost
	ValueAtPrice     money.Money // sellable units x selling price
}

// TotalQty is every unit physically on hand.
func (r StockRow) TotalQty() int64 {
	return r.SellableQty + r.QuarantineQty + r.ExpiredQty + r.RecalledQty
}

// LowStock reports whether sellable stock has reached the reorder level.
// A reorder level of 0 means "no alert wanted".
func (r StockRow) LowStock() bool {
	return r.ReorderThreshold > 0 && r.SellableQty <= r.ReorderThreshold
}

// ProfitReport is an ESTIMATE based on recorded cost and selling price. It is
// not an accounting profit-and-loss statement.
type ProfitReport struct {
	SalesCount      int64
	GrossSales      money.Money // sum of sale subtotals
	Discounts       money.Money
	TaxCollected    money.Money
	TotalCharged    money.Money // subtotal - discounts + tax
	RefundsTotal    money.Money // refunded for sales/returns in the period (including tax)
	RefundsNet      money.Money // refunds excluding tax
	NetRevenue      money.Money // (subtotal - discounts) - RefundsNet; excludes tax
	CostOfGoodsSold money.Money // cost of units sold and not returned
	GrossProfit     money.Money // NetRevenue - CostOfGoodsSold
	CashReceived    money.Money // payments recorded as cash
	NonCashReceived money.Money // card / wallet / other labels
	Expenses        money.Money // operating expenses recorded in the period
	NetProfit       money.Money // GrossProfit - Expenses (estimate only)
}

// PaymentMethodRow is one line of the payment-method breakdown.
type PaymentMethodRow struct {
	Method PaymentMethod
	Count  int64
	Amount money.Money
}

// SupplierBalanceRow shows what is still owed to one supplier.
type SupplierBalanceRow struct {
	SupplierID int64
	Name       string
	Purchases  money.Money
	Paid       money.Money
	Returns    money.Money
	Balance    money.Money
}

// Dashboard is the summary shown on the home screen. Every value is read from
// the database; nothing is sample data.
type Dashboard struct {
	TodaySalesCount       int64
	TodayTotal            money.Money
	TodayRefunds          money.Money
	TodayProfit           money.Money
	TodayExpenses         money.Money
	TodayCustomerPayments money.Money
	OutstandingCredit     money.Money
	SupplierPayable       money.Money
	CashSales             money.Money
	NonCashSales          money.Money
	LowStockCount         int
	NearExpiryBatches     int
	ExpiredBatches        int
	CustomerCount         int
	HeldSalesCount        int
	Trend                 []DailySalesRow // last 7 days, oldest first
	Recent                []Sale
	RecentReturns         []Return
	TopMedicines          []MedicineSalesRow
	PaymentBreakdown      []PaymentMethodRow
}
