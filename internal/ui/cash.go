package ui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
)

// ---- cash drawer -----------------------------------------------------------

func (u *UI) cashScreen() fyne.CanvasObject {
	status := widget.NewLabel("")
	status.TextStyle = fyne.TextStyle{Bold: true}
	status.Wrapping = fyne.TextWrapWord
	summaryL := widget.NewLabel("")
	summaryL.Wrapping = fyne.TextWrapWord
	var current domain.CashSession
	openNow := false

	table := newDataTable([]string{"Opened", "Opened by", "Opening", "Closed", "Closed by", "Expected", "Counted", "Difference", "Notes"},
		[]float32{140, 120, 100, 140, 120, 100, 100, 100, 220})
	aligns := make([]fyne.TextAlign, 9)
	for _, c := range []int{2, 5, 6, 7} {
		aligns[c] = fyne.TextAlignTrailing
	}
	table.SetColumnAlignments(aligns)

	stateMsg := widget.NewLabel("Loading cash sessions...")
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

	var openBtn, adjustBtn, closeBtn *widget.Button
	var primaryActions *fyne.Container
	var load func()
	load = func() {
		s, ok, err := u.app.CurrentCashSession(u.ctx(), u.token)
		if err != nil {
			u.fail(err)
			return
		}
		current, openNow = s, ok
		if !ok {
			status.SetText("No cash drawer session is open.")
			summaryL.SetText("Open a drawer at the start of a shift so cash sales, refunds, expenses and adjustments are compared with a counted amount at the end.")
			if openBtn != nil {
				openBtn.Enable()
				openBtn.Importance = widget.HighImportance
				adjustBtn.Disable()
				adjustBtn.Importance = widget.MediumImportance
				closeBtn.Disable()
				closeBtn.Importance = widget.MediumImportance
				if primaryActions != nil {
					primaryActions.Objects = []fyne.CanvasObject{tall(openBtn)}
					primaryActions.Refresh()
				}
			}
		} else {
			status.SetText(fmt.Sprintf("Drawer open since %s by %s. Opening cash %s.",
				s.OpenedAt.Local().Format("2006-01-02 15:04"), s.OpenedByName, u.fmtMoney(s.OpeningCash)))
			if sum, err := u.app.CashSummaryForSession(u.ctx(), u.token, s.ID); err == nil {
				summaryL.SetText(fmt.Sprintf("Cash sales %s; cash refunds %s; customer payments %s; supplier payments %s; supplier refunds %s; cash expenses %s; adjustments %s. Expected in drawer: %s.",
					u.fmtMoney(sum.CashSales), u.fmtMoney(sum.CashRefunds), u.fmtMoney(sum.CustomerCashPayments),
					u.fmtMoney(sum.SupplierCashPayments), u.fmtMoney(sum.SupplierCashRefunds), u.fmtMoney(sum.CashExpenses),
					u.fmtMoney(sum.Adjustments), u.fmtMoney(sum.ExpectedCash)))
			} else {
				summaryL.SetText("Could not calculate the expected drawer amount: " + application.Friendly(err))
			}
			if openBtn != nil {
				openBtn.Disable()
				openBtn.Importance = widget.MediumImportance
				adjustBtn.Enable()
				adjustBtn.Importance = widget.MediumImportance
				closeBtn.Enable()
				closeBtn.Importance = widget.HighImportance
				if primaryActions != nil {
					primaryActions.Objects = []fyne.CanvasObject{tall(closeBtn)}
					primaryActions.Refresh()
				}
			}
		}
		sessions, err := u.app.ListCashSessions(u.ctx(), u.token)
		if err != nil {
			u.fail(err)
			return
		}
		var rows [][]string
		for _, s := range sessions {
			closed := "Open"
			closedBy := "-"
			if !s.ClosedAt.IsZero() {
				closed = s.ClosedAt.Local().Format("2006-01-02 15:04")
				closedBy = s.ClosedByName
			}
			rows = append(rows, []string{s.OpenedAt.Local().Format("2006-01-02 15:04"), s.OpenedByName,
				u.fmtMoney(s.OpeningCash), closed, closedBy, u.fmtMoney(s.ExpectedCash),
				u.fmtMoney(s.ClosingCash), u.fmtMoney(s.Difference), s.Notes})
		}
		table.SetRows(rows)
		if len(sessions) == 0 {
			if openBtn != nil {
				setState("No cash sessions yet", "Use Open drawer to start tracking cash.")
			}
		} else {
			hideState()
		}
	}

	openBtn = widget.NewButton("Open drawer", func() {
		opening := widget.NewEntry()
		opening.SetPlaceHolder("cash already in the drawer")
		notes := widget.NewEntry()
		u.formDialog("Open cash drawer", "Open drawer", container.New(verticalGapLayout{gap: spaceS},
			container.NewVBox(fieldLabel("Opening cash"), tall(opening)),
			container.NewVBox(fieldLabel("Notes"), tall(notes))), fyne.NewSize(440, 240), func() error {
			amt, err := parseMoneyField("opening cash", orZero(opening.Text))
			if err != nil {
				return err
			}
			if _, err := u.app.OpenCashSession(u.ctx(), u.token, amt, notes.Text); err != nil {
				return err
			}
			load()
			return nil
		})
		u.win.Canvas().Focus(opening)
	})
	openBtn.Importance = widget.HighImportance
	adjustBtn = widget.NewButton("Paid in / paid out", func() {
		amount := widget.NewEntry()
		amount.SetPlaceHolder("positive = paid in, negative = paid out")
		reason := widget.NewEntry()
		reason.SetPlaceHolder("why the drawer changed")
		u.formDialog("Cash adjustment", "Record", container.NewVBox(
			container.New(verticalGapLayout{gap: spaceS},
				container.NewVBox(fieldLabel("Amount"), tall(amount)),
				container.NewVBox(fieldLabel("Reason *"), tall(reason))),
			hint("Use this for small corrections such as changing a note for coins. Every adjustment is in the audit log.")),
			fyne.NewSize(460, 260), func() error {
				amt, err := parseSignedMoneyField("amount", amount.Text)
				if err != nil {
					return err
				}
				if _, err := u.app.AddCashAdjustment(u.ctx(), u.token, amt, reason.Text); err != nil {
					return err
				}
				load()
				return nil
			})
		u.win.Canvas().Focus(amount)
	})
	closeBtn = widget.NewButton("Close drawer / cash-up", func() {
		if !openNow {
			u.info("No open drawer", "Open a drawer before closing it.")
			return
		}
		expected, err := u.app.CashSummaryForSession(u.ctx(), u.token, current.ID)
		if err != nil {
			u.fail(err)
			return
		}
		counted := widget.NewEntry()
		counted.SetPlaceHolder("counted cash in the drawer")
		notes := widget.NewEntry()
		u.formDialog("Close cash drawer", "Close drawer", container.New(verticalGapLayout{gap: spaceS},
			widget.NewLabel(fmt.Sprintf("Expected in drawer: %s", u.fmtMoney(expected.ExpectedCash))),
			container.NewVBox(fieldLabel("Counted cash *"), tall(counted)),
			container.NewVBox(fieldLabel("Notes"), tall(notes)),
			hint("A difference is stored and shown, not hidden. Investigate large differences before the next shift.")),
			fyne.NewSize(500, 300), func() error {
				amt, err := parseMoneyField("counted cash", counted.Text)
				if err != nil {
					return err
				}
				s, err := u.app.CloseCashSession(u.ctx(), u.token, amt, notes.Text)
				if err != nil {
					return err
				}
				load()
				u.info("Drawer closed", fmt.Sprintf("Expected %s, counted %s, difference %s.",
					u.fmtMoney(s.ExpectedCash), u.fmtMoney(s.ClosingCash), u.fmtMoney(s.Difference)))
				return nil
			})
		u.win.Canvas().Focus(counted)
	})
	refresh := widget.NewButton("Refresh", load)
	primaryActions = container.NewHBox()
	load()
	top := container.New(verticalGapLayout{gap: spaceM},
		u.pageHeader("Cash Drawer", primaryActions),
		surfaceCardWithPadding(container.New(verticalGapLayout{gap: spaceS},
			container.NewHBox(tall(adjustBtn), tall(refresh)),
			status,
			summaryL,
			hint("Expected cash = opening cash + cash sales - cash refunds + customer payments - supplier payments + supplier refunds - cash expenses + adjustments. Cash expenses dated today are linked to the open shift so same-day shifts do not double-count them. Card and wallet payments are not in the drawer."),
		), spaceL),
	)
	return container.NewBorder(top, nil, nil, nil, container.NewStack(table, stateBox))
}
