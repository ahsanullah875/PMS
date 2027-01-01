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
	stateContent := container.New(verticalGapLayout{gap: spaceS}, stateMsg, stateDetail, container.NewCenter(stateActions))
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
	clearSearch := widget.NewButton("Clear search", func() {
		search.SetText("")
		u.win.Canvas().Focus(search)
	})
	retry := widget.NewButton("Retry", func() {
		if reload != nil {
			reload()
		}
	})
	add := widget.NewButtonWithIcon("Add expense", theme.ContentAddIcon(), func() {
		u.expenseForm(domain.Expense{}, reload)
	})
	add.Importance = widget.HighImportance
	emptyAdd := widget.NewButtonWithIcon("Add expense", theme.ContentAddIcon(), func() {})
	emptyAdd.Importance = widget.HighImportance
	var updateActions func()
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
			if updateActions != nil {
				updateActions()
			}
			setState("Could not load expenses", application.Friendly(err), tall(retry))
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
		if updateActions != nil {
			updateActions()
		}
		totalL.SetText(fmt.Sprintf("%d expense(s), total %s", len(rows), u.fmtMoney(money.Money(total))))
		if len(rows) > 0 {
			hideState()
			return
		}
		if filter != "" {
			setState("No expenses match your search", fmt.Sprintf("No category or description matches %q.", strings.TrimSpace(search.Text)), tall(clearSearch))
			return
		}
		setState("No expenses in this date range", "Change the dates or add an expense.", tall(emptyAdd))
	}
	search.OnChanged = func(string) { reload() }
	search.OnSubmitted = func(string) { reload() }
	from.OnSubmitted = func(string) { reload() }
	to.OnSubmitted = func(string) { reload() }

	selected := func() (domain.Expense, bool) {
		if table.selected < 0 || table.selected >= len(expenses) {
			u.info("Select an expense", "Click a row in the table first.")
			return domain.Expense{}, false
		}
		return expenses[table.selected], true
	}
	emptyAdd.OnTapped = func() { u.expenseForm(domain.Expense{}, reload) }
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
		u.confirmAction("Delete expense", fmt.Sprintf("Delete %s (%s) dated %s?\n\nThis is recorded in the audit log.", e.Category, u.fmtMoney(e.Amount), e.ExpenseDate.Format(domain.DateLayout)), "Delete expense", func() {
			if err := u.app.DeleteExpense(u.ctx(), u.token, e.ID); err != nil {
				u.fail(err)
				return
			}
			reload()
		})
	})
	show := widget.NewButton("Apply filters", reload)
	updateActions = func() {
		selected := table.selected >= 0 && table.selected < len(expenses)
		if selected {
			edit.Enable()
			del.Enable()
		} else {
			edit.Disable()
			del.Disable()
		}
	}
	table.onSelect = func(int) { updateActions() }

	reload()
	show.Importance = widget.MediumImportance
	filterPanel := surfaceCardWithPadding(container.New(verticalGapLayout{gap: spaceS},
		container.NewBorder(nil, nil,
			container.NewHBox(
				container.NewVBox(fieldLabel("From"), container.NewGridWrap(fyne.NewSize(150, 44), tall(from))),
				container.NewVBox(fieldLabel("To"), container.NewGridWrap(fyne.NewSize(150, 44), tall(to))),
			),
			tall(show),
			container.NewVBox(fieldLabel("Category or description"), tall(search))),
		container.NewBorder(nil, nil, container.NewHBox(tall(edit), tall(del)), nil, totalL),
		hint("Operating expenses (rent, salaries, utilities, transport...) reduce estimated net profit. Only administrators can record or change them."),
	), spaceL)
	top := container.New(verticalGapLayout{gap: spaceM}, u.pageHeader("Expenses", tall(add)), filterPanel)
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
	content := container.New(verticalGapLayout{gap: spaceS},
		container.NewVBox(fieldLabel("Category *"), tall(category)),
		container.NewVBox(fieldLabel("Description"), tall(description)),
		container.NewVBox(fieldLabel("Amount *"), tall(amount)),
		container.NewVBox(fieldLabel("Date *"), tall(date)),
		container.NewVBox(fieldLabel("Paid by"), tall(method)),
		container.NewVBox(fieldLabel("Reference"), tall(ref)),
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
	u.win.Canvas().Focus(category)
}
