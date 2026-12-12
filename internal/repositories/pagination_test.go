package repositories

import "testing"

func TestPageRequestNormalize(t *testing.T) {
	tests := []struct {
		name  string
		input PageRequest
		want  PageRequest
	}{
		{
			"default",
			PageRequest{},
			PageRequest{Number: 1, Size: 20},
		},
		{
			"negative values",
			PageRequest{Number: -5, Size: -10},
			PageRequest{Number: 1, Size: 20},
		},
		{
			"valid",
			PageRequest{Number: 2, Size: 50},
			PageRequest{Number: 2, Size: 50},
		},
		{
			"minimum size",
			PageRequest{Number: 1, Size: 1},
			PageRequest{Number: 1, Size: 1},
		},
		{
			"maximum size",
			PageRequest{Number: 1, Size: 100},
			PageRequest{Number: 1, Size: 100},
		},
		{
			"excessive size",
			PageRequest{Number: 1, Size: 999},
			PageRequest{Number: 1, Size: 100},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.input.Normalize()

			if got != tt.want {
				t.Errorf(
					"got %+v, want %+v",
					got, tt.want,
				)
			}
		})
	}
}

func TestPageInfo(t *testing.T) {
	tests := []struct {
		name     string
		request  PageRequest
		total    int64
		number   int
		pages    int64
		first    int64
		last     int64
		previous bool
		next     bool
	}{
		{
			"empty",
			PageRequest{Number: 1, Size: 20},
			0, 1, 1, 0, 0, false, false,
		},
		{
			"first page",
			PageRequest{Number: 1, Size: 20},
			45, 1, 3, 1, 20, false, true,
		},
		{
			"middle page",
			PageRequest{Number: 2, Size: 20},
			45, 2, 3, 21, 40, true, true,
		},
		{
			"last page",
			PageRequest{Number: 3, Size: 20},
			45, 3, 3, 41, 45, true, false,
		},
		{
			"out of range",
			PageRequest{Number: 100, Size: 20},
			45, 3, 3, 41, 45, true, false,
		},
		{
			"exact multiple",
			PageRequest{Number: 2, Size: 20},
			40, 2, 2, 21, 40, true, false,
		},
		{
			"single item",
			PageRequest{},
			1, 1, 1, 1, 1, false, false,
		},
		{
			"empty out of range",
			PageRequest{Number: 99, Size: 20},
			0, 1, 1, 0, 0, false, false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := newPageInfo(
				tt.request,
				tt.total,
			)

			if info.Number != tt.number ||
				info.TotalPages != tt.pages ||
				info.Total != tt.total ||
				info.FirstItem() != tt.first ||
				info.LastItem() != tt.last ||
				info.HasPrevious() != tt.previous ||
				info.HasNext() != tt.next {
				t.Errorf(
					"unexpected page info: %+v",
					info,
				)
			}
		})
	}
}
