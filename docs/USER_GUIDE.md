# User guide

Keyboard shortcuts: **Ctrl+N** or **F1** new sale (Point of Sale) · **F2** focus the search box · **F10** complete the sale.

The menu is grouped into Sales, Stock, Money and Admin. Change your password or log out from the menu under your name at the top right.

## Roles

| | Admin | Pharmacist | Cashier |
|---|---|---|---|
| Sell, view own sales | ✔ | ✔ | ✔ |
| View all sales | ✔ | ✔ | ✘ |
| Search medicines, view inventory | ✔ | ✔ | ✔ (view only) |
| Add/edit/archive medicines, suppliers | ✔ | ✔ | ✘ |
| Purchases, receive stock, adjust stock, recall, release quarantine | ✔ | ✔ | ✘ |
| Returns, cancellations and supplier returns | ✔ | ✔ | ✘ |
| Customer accounts and payments | ✔ | ✔ | ✔ |
| Cash drawer open/close and adjustments | ✔ | ✔ | ✔ |
| Expenses | ✔ | ✘ | ✘ |
| Discount above the cashier limit | ✔ | ✘ | ✘ |
| Reports, dashboard | ✔ | ✔ | ✘ |
| Audit log | ✔ | ✘ | ✘ |
| Users, settings, backup/restore | ✔ | ✘ | ✘ |

Menus a user cannot use are hidden, and the program also refuses the action if it is attempted another way.

## Setting up (admin)

1. **Settings**: pharmacy name, address, phone, currency symbol, receipt footer, reorder level, near-expiry alert days, cashier discount limit.
   Leave **tax off** until your accountant tells you the correct treatment for your products.
2. **Suppliers → Add supplier**.
3. **Medicines → Add medicine**. Required: name, dosage form, **stock unit** (tablet, capsule, bottle, vial...). Everything is counted in this unit.
   For strips/boxes, enter *units per pack* and a *pack name*. A barcode (optional) must be unique among active medicines.
4. **Users → Add user** for each cashier or pharmacist. Cashiers sell and handle customers/cash; pharmacists also manage medicines, stock, purchases and returns.

When running with `--demo`, **Settings** contains **Load one year of sample data**. It is available only in the separate demo database and adds a complete sample business year: medicines, stock, suppliers, purchases, customers, sales, returns, customer and supplier payments, expenses and cash sessions.

## Medicines list

**Medicines** opens with the search box focused. Type part of a name, generic name, brand or barcode to filter the list. A barcode scanner types the code and presses Enter; a single match is selected.

* Columns resize with the window. Scroll horizontally only on narrow screens.
* Text columns align left. **Sellable stock** and **Reorder at** align right.
* A medicine at or below its reorder level shows **Low** in Status. Zero sellable stock shows **Out**. The row is also coloured and marked.
* **Edit** and **Archive** / **Restore** stay disabled until you select a row. Double-click a row or press Enter to edit it.
* **Archive** hides the medicine without deleting history. **Restore** brings it back. Tick **Show archived** to see archived medicines.

The sidebar sections (Sales, Stock, Money, Admin) are labels, not buttons. Click a menu item to open it. On a small window the sidebar scrolls.

## Receiving stock (purchases)

1. **Purchases → New purchase**. Choose the supplier, enter the supplier's invoice number and date.
2. **Add item**: pick the medicine, enter **batch number, expiry date, quantity, purchase cost and selling price per unit**.
   Tick *Enter quantity and cost per pack* if the invoice is in packs.
   Expired stock cannot be received.
3. **Save draft.** Nothing changes in your inventory yet.
4. When the goods arrive and match the invoice, select the purchase and press **Receive stock**.
   Stock is added once. Pressing it again is refused, and the same supplier invoice number cannot be entered twice.
5. Wrong purchase? **Cancel purchase** (drafts always; received purchases only if none of the stock was sold or adjusted).
6. **Record supplier payment** tracks what you have paid against the invoice, with method and reference.
7. **Return to supplier…** sends damaged or wrong stock back. Enter the quantity, a reason and whether the supplier gave a credit note or a cash/card refund.
   The batch quantity and the amount owed on the invoice are reduced; the original invoice is never deleted. Credits are
   proportional to the invoice's net value, so purchase discounts and extra costs are shared across returned units.
   **Supplier returns** shows the history.

Each received item becomes its own **batch**. The same medicine can have many batches with different expiry dates and prices.

## Selling (Point of Sale)

1. Scan a barcode (the scanner types it and presses Enter) **or** type part of a name and click a result. Each click adds one unit.
2. Adjust the cart with **+1, −1, Set quantity, Remove**. The price shown is for the batch that will be sold first.
3. Optionally type a **discount amount**. A cashier's limit is shown; larger discounts need an admin.
4. Choose a **customer**. *Walk-in customer* must pay in full. A customer with available credit may leave a balance due; the service checks the limit again at checkout.
5. Pay with one method, or press **Add payment** to split the total across cash, card, wallet or other. For cash, type the amount received; the change is shown.
6. Press **Complete sale** (or F10). The receipt appears. **Print to default printer** sends it to the printer, or **Save and open receipt** opens the saved text file in your default program.
7. Serving someone else? **Hold cart** parks the cart with an optional note. **Resume held** brings it back; the hold is removed so the same cart cannot be sold twice. Holding does **not** reserve stock.

How stock is chosen: **FEFO**, first expired, first out. The batch expiring soonest is used first; a sale larger than one batch continues into the next.
Expired, recalled and quarantined stock is never sold. If the stock is not enough you are told which medicine is short and nothing is sold.

If you click **Complete sale** twice, or the program retries, only one sale is recorded.

## Customer accounts

**Customers → Add customer**. Set a **credit limit**; `0` means cash only. The list shows the outstanding balance and available credit.

* **Record payment** receives money against the oldest unpaid sales first. Overpayment is refused because this version does not keep store credit.
* **Statement** shows the customer's sales, amounts paid/due and every payment received.
* **Archive** or **Restore** hides a customer without deleting history. A customer who still owes money cannot be archived.

On a credit sale, the sale stores `amount_paid`, `due_amount` and a payment status. If the customer returns goods while still owing, the refund reduces the debt first and only the remainder is paid out as cash/card.

## Returns and cancellations (admin)

**Sales History**: find the sale (date range or receipt number).

* **Return items…**: enter how many units of each line came back, a reason and the refund method. The refund is the customer's fair share of what they paid
  (including any discount and tax). You cannot return more than was sold. If the sale still has a balance due, the refund reduces that debt first; only the remainder is paid out.
* **Cancel whole sale…**: only for sales with no returns yet.

Returned stock is **not** put back on the shelf. It goes into a **quarantine** batch. After inspecting it, an admin opens **Inventory → Quarantine**,
selects the batch and presses **Release quarantine** (with an inspection note). Expired items cannot be released.
Nothing is ever deleted: the original sale, the return and the stock movements all stay in the history.

## Inventory (admin)

* Filters: all stock, expiring soon, expired, quarantine, recalled.
* **Adjust stock**: add or remove units with a **required reason** (damage, count correction, disposal of expired stock). Stock cannot go below zero.
* **Recall batch**: stops all sales from a batch.
* **Change price**: new selling price for one batch.
* **Stock movements for batch**: every change with the user and reason.

## Expenses

**Expenses → Add expense** records rent, salaries, utilities, transport and similar costs. Enter a category, amount, date, how it was paid and an optional reference.
Expenses are included in the estimated net profit and cash-drawer reconciliation when paid in cash. Only administrators can add, edit or delete them; every change is audited.

## Cash drawer

Open the drawer at the start of a shift with the **opening cash** already in it. During the shift the screen shows the expected amount from cash sales, cash refunds,
customer cash payments, supplier cash payments/refunds, cash expenses and adjustments. Use **Paid in / paid out** for small corrections with a required reason.
At the end, count the drawer and press **Close drawer / cash-up**; the difference between expected and counted is stored and shown, never hidden.

## Reports (admin/pharmacist)

Choose a report and dates, then **Show report**; **Export CSV…** saves it for a spreadsheet.
*Estimated gross profit* is `net sales (excluding tax) − recorded cost of the units sold`. Operating expenses are then subtracted to show an estimated net profit.
It still ignores wastage, expiry write-offs and other adjustments, so it is **not** an accounting profit statement.

## Backups

Do a backup at the end of every day and copy it off the computer. See the README for the restore procedure.

## Changing your password

Top right: **Change password**. Admins can reset another user's password in **Users**.
