package tui

import "strings"

// RenderQRHalfBlocks renders a QR boolean matrix (true = dark module) using
// Unicode half-block characters (▀, ▄, █, space) with a 1-module white quiet
// zone so two QR rows occupy one terminal row.
//
// Because terminals typically have dark backgrounds, inverted=true (default for
// dark themes) draws light blocks for quiet/white modules and dark space for
// dark modules, producing a crisp scannable QR code on dark terminals.
func RenderQRHalfBlocks(matrix [][]bool, darkTerminal bool) []string {
	n := len(matrix)
	if n == 0 {
		return nil
	}
	// Add 1-module quiet zone around the QR code.
	size := n + 2
	at := func(r, c int) bool {
		if r < 1 || c < 1 || r > n || c > n {
			return false // quiet zone is light (false)
		}
		row := matrix[r-1]
		if c-1 >= len(row) {
			return false
		}
		return row[c-1]
	}

	// On dark terminals, we light up the WHITE modules so phone cameras see
	// dark squares on a bright background.
	lit := func(r, c int) bool {
		dark := at(r, c)
		if darkTerminal {
			return !dark
		}
		return dark
	}

	lines := make([]string, 0, (size+1)/2)
	for r := 0; r < size; r += 2 {
		var b strings.Builder
		b.Grow(size * 3)
		for c := 0; c < size; c++ {
			top := lit(r, c)
			bot := false
			if r+1 < size {
				bot = lit(r+1, c)
			} else if darkTerminal {
				// Bottom padding half-row matches quiet zone when size is odd.
				bot = true
			}
			switch {
			case top && bot:
				b.WriteRune('█')
			case top && !bot:
				b.WriteRune('▀')
			case !top && bot:
				b.WriteRune('▄')
			default:
				b.WriteRune(' ')
			}
		}
		lines = append(lines, b.String())
	}
	return lines
}
