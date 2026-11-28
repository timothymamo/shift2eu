package wire

import (
	"github.com/timothymamo/shift2eu/internal/adapter/report/htmlreport"
	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
	"github.com/timothymamo/shift2eu/internal/adapter/source/inventoryfile"
	"github.com/timothymamo/shift2eu/internal/adapter/target/ovhcloud"
	"github.com/timothymamo/shift2eu/internal/adapter/target/scaleway"
	"github.com/timothymamo/shift2eu/internal/adapter/target/upcloud"
	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/web"
)

// Deps returns the adapters of the web adapter, as the package documentation
// lists them. Every call returns a new Deps; constructing it reads nothing:
// a catalog is loaded, and a reporter built, only when a run asks for it.
func Deps() web.Deps {
	return web.Deps{
		NewInventorySource: func(doc []byte) analysis.InventorySource {
			return inventoryfile.FromBytes(doc)
		},
		Targets: map[string]func() analysis.CatalogSource{
			"ovhcloud": func() analysis.CatalogSource { return ovhcloud.New() },
			"scaleway": func() analysis.CatalogSource { return scaleway.New() },
			"upcloud":  func() analysis.CatalogSource { return upcloud.New() },
		},
		// web.Version is version.String(), the line cmd/shift2eu gives its PDF
		// reporter, so the page's PDF names the same build as the CLI's.
		PDF: web.Format{
			NewReporter:           func() analysis.Reporter { return pdfreport.New(web.Version()) },
			NewComparisonReporter: func() analysis.ComparisonReporter { return pdfreport.New(web.Version()) },
		},
		HTML: web.Format{
			NewReporter:           func() analysis.Reporter { return htmlreport.New() },
			NewComparisonReporter: func() analysis.ComparisonReporter { return htmlreport.New() },
		},
	}
}
