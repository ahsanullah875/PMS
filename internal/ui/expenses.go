package ui

import (
	"errors"
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

// ---- expenses --------------------------------------------------------------

func (u *UI) expensesScreen() fyne.CanvasObject {
	from := newDateEntry(u.app.Today().AddDate(0, 0, -30))
	to := newDateEntry(u.app.Today())
	search := widget.NewEntry()
	search.SetPlaceHolder("Filter by category or description...")
	table := newDataTable([]string{"Date", "Category", "Description", "Amount", "Method", "Reference", "Recorded by"},
		[]float32{110, 130, 260, 110, 110, 150, 130})
	aligns := make([]fyne.TextAlign, 7)
	aligns[3] = fyne.TextAlignTrailing
	table.SetColumnAlignments(aligns)
	totalL := widget.NewLabelWithStyle("", fyne.TextAlignTrailing, fyne.TextStyle{Bold: true})
	var expenses []domain.Expense

	stateMsg := widget.NewLabel("Loading expenses...")
	stateMsg.Alignment = fyne.TextAlignCenter
	stateMsg.Wrapping = fyne.TextWrapWord
	stateMsg.Importance = widget.MediumImportance
	stateDetail := widget.NewLabel("")
	stateDetail.Alignment = fyne.TextAlignCenter
	stateDetail.Wrapping = fyne.TextWrapWord
	stateActions := container.NewHBox()
	stateContent := container.NewVBox(stateMsg, stateDetail, container.NewCenter(stateActions))
	stateBox := container.NewCenter(container.NewGridWrap(fyne.NewSize(460, 140), stateContent))

	setState := func(msg, detail string, actions ...fyne.CanvasObject) {
		stateMsg.SetText(msg)
		stateDetail.SetText(detail)
		stateActions.Objects = actions
		stateActions.Refresh()
		stateBox.Refresh()
		table.Hide()
		stateBox.Show()
	}
	hideState := func() {
		stateMsg.SetText("")
		stateDetail.SetText("")
		stateActions.Objects = nil
		stateActions.Refresh()
		table.Show()
		stateBox.Hide()
	}

	var reload func()
	reload = func() {
		f, err := dateValue(from, "from date")
		if err != nil {
			u.fail(err)
			return
		}
		t, err := dateValue(to, "to date")
		if err != nil {
			u.fail(err)
			return
		}
		list, err := u.app.ListExpenses(u.ctx(), u.token, repository.ExpenseFilter{From: f, To: t})
		if err != nil {
			if errors.Is(err, domain.ErrUnauthenticated) {
				u.fail(err)
				return
			}
			expenses = nil
			table.SetRows(nil)
			setState("Could not load expenses", application.Friendly(err), widget.NewButton("Retry", func() { reload() }))
			return
		}
		filter := strings.ToLower(strings.TrimSpace(search.Text))
		expenses = nil
		var rows [][]string
		var total int64
		for _, e := range list {
			if filter != "" && !strings.Contains(strings.ToLower(e.Category+" "+e.Description), filter) {
				continue
			}
			expenses = append(expenses, e)
			total += int64(e.Amount)
			rows = append(rows, []string{e.ExpenseDate.Format(domain.DateLayout), e.Category, e.Description,
				u.fmtMoney(e.Amount), methodLabel(e.PaymentMethod), e.Reference, e.CreatedByName})
		}
		table.SetRows(rows)
		totalL.SetText(fmt.Sprintf("%d expense(s), total %s", len(rows), u.fmtMoney(money.Money(total))))
		if len(rows) > 0 {
			hideState()
			return
		}
		if filter != "" {
			clearBtn := widget.NewButton("Clear search", func() { search.SetText("") })
			setState("No expenses match your search", fmt.Sprintf("No category or description matches %q.", strings.TrimSpace(search.Text)), clearBtn)
			return
		}
		addBtn := widget.NewButtonWithIcon("Add expense", theme.ContentAddIcon(), func() { u.expenseForm(domain.Expense{}, reload) })
		addBtn.Importance = widget.HighImportance
		setState("No expenses yet", "Record rent, salaries, utilities and other costs.", addBtn)
	}
	search.OnChanged = func(string) { reload() }

	selected := func() (domain.Expense, bool) {
		if table.selected < 0 || table.selected >= len(expenses) {
			u.info("Select an expense", "Click a row in the table first.")
			return domain.Expense{}, false
		}
		return expenses[table.selected], true
	}
	add := widget.NewButtonWithIcon("Add expense", theme.ContentAddIcon(), func() { u.expenseForm(domain.Expense{}, reload) })
	add.Importance = widget.HighImportance
	edit := widget.NewButton("Edit", func() {
		if e, ok := selected(); ok {
			u.expenseForm(e, reload)
		}
	})
	del := widget.NewButton("Delete", func() {
		e, ok := selected()
		if !ok {
			return
		}
		u.confirm("Delete expense", fmt.Sprintf("Delete %s (%s) dated %s?\n\nThis is recorded in the audit log.", e.Category, u.fmtMoney(e.Amount), e.ExpenseDate.Format(domain.DateLayout)), func() {
			if err := u.app.DeleteExpense(u.ctx(), u.token, e.ID); err != nil {
				u.fail(err)
				return
			}
			reload()
		})
	})
	show := widget.NewButton("Show", reload)
	show.Importance = widget.HighImportance

	reload()
	top := container.NewVBox(
		pageHeader("Expenses", add),
		container.NewHBox(widget.NewLabel("From"), container.NewGridWrap(fyne.NewSize(150, 36), from),
			widget.NewLabel("To"), container.NewGridWrap(fyne.NewSize(150, 36), to),
			container.NewGridWrap(fyne.NewSize(240, 36), search), show),
		container.NewHBox(edit, del, spacer(), totalL),
		hint("Operating expenses (rent, salaries, utilities, transport...) reduce the estimated net profit. Only administrators can record or change them."))
	return container.NewBorder(top, nil, nil, nil, container.NewStack(table, stateBox))
}

func (u *UI) expenseForm(e domain.Expense, onSaved func()) {
	editing := e.ID != 0
	category := widget.NewEntry()
	category.SetText(e.Category)
	category.SetPlaceHolder("e.g. Rent, Salaries, Utilities")
	description := widget.NewEntry()
	description.SetText(e.Description)
	amount := widget.NewEntry()
	amount.SetText(e.Amount.String())
	date := newDateEntry(u.app.Today())
	if !e.ExpenseDate.IsZero() {
		date.SetDate(e.ExpenseDate)
	}
	method := widget.NewSelect(methodLabels, nil)
	method.SetSelectedIndex(0)
	for i, m := range methodValues {
		if m == e.PaymentMethod {
			method.SetSelectedIndex(i)
		}
	}
	ref := widget.NewEntry()
	ref.SetText(e.Reference)
	content := widget.NewForm(
		widget.NewFormItem("Category *", category),
		widget.NewFormItem("Description", description),
		widget.NewFormItem("Amount *", amount),
		widget.NewFormItem("Date *", date),
		widget.NewFormItem("Paid by", method),
		widget.NewFormItem("Reference", ref),
	)
	heading := "Add expense"
	if editing {
		heading = "Edit expense"
	}
	u.formDialog(heading, "Save", content, fyne.NewSize(500, 420), func() error {
		amt, err := parseMoneyField("amount", amount.Text)
		if err != nil {
			return err
		}
		d, err := dateValue(date, "expense date")
		if err != nil {
			return err
		}
		i := method.SelectedIndex()
		if i < 0 || i >= len(methodValues) {
			return fmt.Errorf("choose how the expense was paid")
		}
		e.Category, e.Description, e.Amount = category.Text, description.Text, amt
		e.ExpenseDate, e.PaymentMethod, e.Reference = d, methodValues[i], ref.Text
		if editing {
			_, err = u.app.UpdateExpense(u.ctx(), u.token, e)
		} else {
			_, err = u.app.CreateExpense(u.ctx(), u.token, e)
		}
		if err != nil {
			return err
		}
		onSaved()
		return nil
	})
}
