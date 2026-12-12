package repositories

import (
	"errors"

	"gorm.io/gorm"
)

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

// PageRequest содержит запрашиваемую страницу
// и количество записей на странице.
type PageRequest struct {
	Number int
	Size   int
}

// PageInfo содержит сведения о фактической странице.
type PageInfo struct {
	Number     int
	Size       int
	Total      int64
	TotalPages int64
}

// PageResult объединяет данные страницы
// и информацию для построения навигации.
type PageResult[T any] struct {
	PageInfo
	Items []T
}

func (p PageRequest) Normalize() PageRequest {
	if p.Number < 1 {
		p.Number = 1
	}

	if p.Size < 1 {
		p.Size = DefaultPageSize
	}

	if p.Size > MaxPageSize {
		p.Size = MaxPageSize
	}

	return p
}

// newPageInfo определяет фактическую страницу
// на основе общего количества записей.
func newPageInfo(
	request PageRequest,
	total int64,
) PageInfo {
	request = request.Normalize()

	totalPages := int64(1)

	if total > 0 {
		totalPages = (total-1)/
			int64(request.Size) + 1
	}

	if int64(request.Number) > totalPages {
		request.Number = int(totalPages)
	}

	return PageInfo{
		Number:     request.Number,
		Size:       request.Size,
		Total:      total,
		TotalPages: totalPages,
	}
}

func (p PageInfo) HasPrevious() bool {
	return p.Number > 1
}

func (p PageInfo) HasNext() bool {
	return int64(p.Number) < p.TotalPages
}

func (p PageInfo) FirstItem() int64 {
	if p.Total == 0 {
		return 0
	}

	return int64(p.Number-1)*
		int64(p.Size) + 1
}

func (p PageInfo) LastItem() int64 {
	if p.Total == 0 {
		return 0
	}

	first := p.FirstItem()
	remaining := p.Total - first + 1

	if remaining < int64(p.Size) {
		return p.Total
	}

	return first + int64(p.Size) - 1
}

// preparePage подсчитывает записи с учётом
// существующих фильтров и ограничивает выдачу.
//
// Вызывать до SELECT отдельных полей, Preload,
// ORDER BY, LIMIT и OFFSET.
func preparePage(
	query *gorm.DB,
	request PageRequest,
) (*gorm.DB, PageInfo, error) {
	var total int64

	err := query.Session(&gorm.Session{}).
		Count(&total).Error

	if err != nil {
		return nil, PageInfo{}, normalizeError(err)
	}

	info := newPageInfo(request, total)

	offset := int64(info.Number-1) *
		int64(info.Size)

	// GORM принимает OFFSET как int.
	if int64(int(offset)) != offset {
		return nil, PageInfo{}, errors.New(
			"смещение страницы превышает допустимый диапазон",
		)
	}

	pageQuery := query.Session(&gorm.Session{}).
		Limit(info.Size).
		Offset(int(offset))

	return pageQuery, info, nil
}
