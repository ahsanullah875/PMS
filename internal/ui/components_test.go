package ui

import (
	"image/color"
	"math"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func TestFieldLabelUsesRegularCaptionStyle(t *testing.T) {
	label, ok := fieldLabel("Medicine").(*widget.Label)
	if !ok {
		t.Fatal("fieldLabel did not return a label")
	}
	if label.TextStyle.Bold {
		t.Fatal("field labels should not be bold")
	}
	if label.SizeName != theme.SizeNameCaptionText {
		t.Fatalf("field label size = %q, want %q", label.SizeName, theme.SizeNameCaptionText)
	}
}

func TestWeightedLayoutReservesGapAndSharesRemainingWidth(t *testing.T) {
	left := canvas.NewRectangle(color.Transparent)
	right := canvas.NewRectangle(color.Transparent)
	weightedLayout{weights: []float32{2, 1}, gap: 16}.Layout(
		[]fyne.CanvasObject{left, right},
		fyne.NewSize(300, 100),
	)

	availableWidth := float32(300 - 16)
	wantLeftWidth := availableWidth * 2 / 3
	wantRightWidth := availableWidth / 3
	if math.Abs(float64(left.Size().Width-wantLeftWidth)) > 0.01 {
		t.Fatalf("left width = %v, want %v", left.Size().Width, wantLeftWidth)
	}
	if math.Abs(float64(right.Position().X-(wantLeftWidth+16))) > 0.01 {
		t.Fatalf("right x = %v, want %v", right.Position().X, wantLeftWidth+16)
	}
	if math.Abs(float64(right.Size().Width-wantRightWidth)) > 0.01 {
		t.Fatalf("right width = %v, want %v", right.Size().Width, wantRightWidth)
	}
}
