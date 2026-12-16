package blinvoicereport

import (
	"sort"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoicereport"
)

// ProductRow is what was sold of one product in one currency (signed:
// credit notes subtract, debit notes add; rejected documents are left out).
type ProductRow struct {
	Rank        int     `json:"rank"`
	Key         string  `json:"key"`
	ProductID   *int64  `json:"productId"`
	Code        *string `json:"code"`
	Description string  `json:"description"`
	Quantity    string  `json:"quantity"`
	Net         string  `json:"net"` // after discount, without tax
	Tax         string  `json:"tax"`
	Total       string  `json:"total"`
	Documents   int     `json:"documents"`
}

// ProductBlock is the products of one currency.
type ProductBlock struct {
	Currency string       `json:"currency"`
	Products int          `json:"products"` // products with sales
	Rows     []ProductRow `json:"rows"`
	Net      string       `json:"net"` // every product
	Tax      string       `json:"tax"`
	Total    string       `json:"total"`
}

// ProductsReport: products sold (all, ranked) or the top N.
type ProductsReport struct {
	Header
	RankBy string         `json:"rankBy"` // AMOUNT (net) | QUANTITY
	Top    int            `json:"top"`    // 0 = every product
	Blocks []ProductBlock `json:"blocks"`
}

// buildProducts converts, merges and ranks the products (pure, tested).
func buildProducts(header Header, rankBy string, top int, sales []invoicereport.ProductSaleS, conv converter) (*ProductsReport, error) {
	report := &ProductsReport{Header: header, RankBy: rankBy, Top: top, Blocks: []ProductBlock{}}
	type acc struct {
		row                       ProductRow
		quantity, net, tax, total int64
	}
	blocks := map[string]map[string]*acc{}
	for _, s := range sales {
		rate, err := units(s.ExchangeRate)
		if err != nil {
			return nil, err
		}
		values := [4]int64{}
		for i, text := range []string{s.Quantity, s.Net, s.Tax, s.Total} {
			if values[i], err = units(text); err != nil {
				return nil, err
			}
		}
		net, currency, err := conv.convert(values[1], s.Currency, rate)
		if err != nil {
			return nil, err
		}
		tax, _, err := conv.convert(values[2], s.Currency, rate)
		if err != nil {
			return nil, err
		}
		total, _, err := conv.convert(values[3], s.Currency, rate)
		if err != nil {
			return nil, err
		}
		if conv.view == ViewLocal && currency != conv.local {
			report.note("NOT_CONVERTED")
		}
		if blocks[currency] == nil {
			blocks[currency] = map[string]*acc{}
		}
		p := blocks[currency][s.ProductKey]
		if p == nil {
			p = &acc{row: ProductRow{Key: s.ProductKey, ProductID: s.ProductID, Code: s.Code, Description: s.Description}}
			blocks[currency][s.ProductKey] = p
		}
		sign := int64(s.Sign)
		p.quantity += sign * values[0]
		p.net += sign * net
		p.tax += sign * tax
		p.total += sign * total
		p.row.Documents += s.Documents
	}
	for _, currency := range sortedCurrencies(blocks) {
		block := ProductBlock{Currency: currency, Rows: []ProductRow{}}
		list := []*acc{}
		var net, tax, total int64
		for _, p := range blocks[currency] {
			net += p.net
			tax += p.tax
			total += p.total
			list = append(list, p)
		}
		sort.Slice(list, func(i, j int) bool {
			a, b := list[i], list[j]
			if rankBy == RankQuantity && a.quantity != b.quantity {
				return a.quantity > b.quantity
			}
			if a.net != b.net {
				return a.net > b.net
			}
			if a.quantity != b.quantity {
				return a.quantity > b.quantity
			}
			return a.row.Key < b.row.Key
		})
		block.Products = len(list)
		for i, p := range list {
			if top > 0 && i >= top {
				break
			}
			p.row.Rank = i + 1
			p.row.Quantity = quantityText(p.quantity)
			p.row.Net, p.row.Tax, p.row.Total = money(p.net), money(p.tax), money(p.total)
			block.Rows = append(block.Rows, p.row)
		}
		block.Net, block.Tax, block.Total = money(net), money(tax), money(total)
		report.Blocks = append(report.Blocks, block)
	}
	return report, nil
}

// quantityText writes a quantity with 3 decimals (the lines have 3).
func quantityText(value int64) string {
	text := money(value)
	return text[:len(text)-2]
}

// CatalogRow is one product of the catalog.
type CatalogRow struct {
	ProductID        int64     `json:"productId"`
	Code             string    `json:"code"`
	Description      string    `json:"description"`
	ProductType      string    `json:"productType"` // GOOD | SERVICE
	Category         *string   `json:"category"`
	UnitOfMeasure    string    `json:"unitOfMeasure"`
	CabysCode        *string   `json:"cabysCode"`
	Currency         string    `json:"currency"`
	SalePrice        string    `json:"salePrice"`
	PriceIncludesTax bool      `json:"priceIncludesTax"`
	TaxRate          string    `json:"taxRate"`
	Status           string    `json:"status"`
	PosQuick         bool      `json:"posQuick"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// CatalogReport: the products of the catalog (not filtered by date).
type CatalogReport struct {
	Header
	Status   string       `json:"status"` // "" = all
	Count    int          `json:"count"`
	Active   int          `json:"active"`
	Inactive int          `json:"inactive"`
	Rows     []CatalogRow `json:"rows"`
}

func buildCatalog(header Header, status string, rows []invoicereport.CatalogRowS) *CatalogReport {
	report := &CatalogReport{Header: header, Status: status, Rows: []CatalogRow{}}
	for _, p := range rows {
		report.Rows = append(report.Rows, CatalogRow{
			ProductID: p.ProductID, Code: p.Code, Description: p.Description, ProductType: p.ProductType,
			Category: p.Category, UnitOfMeasure: p.UnitOfMeasure, CabysCode: p.CabysCode, Currency: p.Currency,
			SalePrice: p.SalePrice, PriceIncludesTax: p.PriceIncludesTax, TaxRate: p.TaxRate, Status: p.Status,
			PosQuick: p.PosQuick, UpdatedAt: p.UpdatedAt,
		})
		if p.Status == "ACTIVE" {
			report.Active++
		} else {
			report.Inactive++
		}
	}
	report.Count = len(report.Rows)
	return report
}
