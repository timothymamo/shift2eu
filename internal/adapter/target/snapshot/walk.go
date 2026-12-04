package snapshot

import (
	"fmt"

	"github.com/timothymamo/shift2eu/internal/adapter/internal/jsondoc"
	"github.com/timothymamo/shift2eu/internal/domain/catalog"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
	"github.com/timothymamo/shift2eu/internal/domain/text"
)

// walk reads the whole document with w, a walker at its start, and returns what
// it holds. The document is a JSON object whose exact schemaVersion key decode
// has found to be 2. jsondoc refuses an unknown, inexact or repeated key, a
// value of the wrong JSON type, a missing key and a string that escapes a lone
// surrogate; walk decides the keys, all of them required but an offering's
// fixedFees (ADR 0026), planBillingCapHours (ADR 0029), global (PRD #581),
// nodeCount and minimumStorageGiB (ADR 0055), and reads every
// value without jsondoc.Walker.Null, so null is refused like any other value of
// the wrong type, and is never read as an absent optional key.
func walk(w *jsondoc.Walker) (document, error) {
	var doc document

	err := w.Object(documentKeys, func(key string) error {
		var err error

		switch key {
		case keySchemaVersion:
			// decode has found the version to be 2, and jsondoc refuses a
			// second schemaVersion key as repeated before its value is read;
			// the walk checks the value again all the same, so it never relies
			// on that.
			err = w.Version(schemaVersion, ErrSchemaVersion)
		case keyTarget:
			doc.target, err = w.String()
		case keySourceURL:
			doc.sourceURL, err = w.String()
		case keyRetrievedOn:
			doc.retrievedOn, err = w.String()
		case keyRegions:
			doc.regions, err = list[string](w)
		case keyDefaultRegion:
			doc.defaultRegion, err = w.String()
		case keyOfferings:
			doc.offerings, err = offerings(w)
		}

		return err
	})
	if err != nil {
		return document{}, err
	}

	return doc, nil
}

// list reads the next value: an array of strings, each escaping no lone
// surrogate, as values of type T. An empty array is an empty, non-nil list.
func list[T ~string](w *jsondoc.Walker) ([]T, error) {
	values := []T{}

	err := w.Array("an array of strings", func(int) error {
		s, err := w.String()
		values = append(values, T(s))

		return err
	})
	if err != nil {
		return nil, err
	}

	return values, nil
}

// offerings reads the offerings list: an array of offering objects, each with
// every key of offeringKeys.
func offerings(w *jsondoc.Walker) ([]offering, error) {
	values := []offering{}

	err := w.Array("an array of objects", func(int) error {
		o, err := readOffering(w)
		values = append(values, o)

		return err
	})
	if err != nil {
		return nil, err
	}

	return values, nil
}

// readOffering reads the next value: an offering object.
func readOffering(w *jsondoc.Walker) (offering, error) {
	var (
		o offering
		// emptyFees refuses an empty fixedFees array, once the object is read.
		emptyFees error
		// zeroCap refuses a planBillingCapHours of 0, once the object is read.
		zeroCap error
		// zeroMinimum refuses a minimumStorageGiB of 0, once the object is read.
		zeroMinimum error
		// globalFalse holds where a "global": false was read, once the object
		// is read, so its error can name the offering.
		globalFalse string
	)

	err := w.Object(offeringKeys, func(key string) error {
		var err error

		switch key {
		case keyName:
			o.name, err = w.String()
		case keyCategories:
			o.categories, err = list[taxonomy.Category](w)
		case keyCapabilities:
			o.capabilities, err = list[taxonomy.Capability](w)
		case keyRegions:
			o.regions, err = list[string](w)
		case keyGlobal:
			o.global, globalFalse, err = global(w)
		case keyPlans:
			o.plans, err = plans(w)
		case keyStoragePrices:
			o.storagePrices, err = prices(w)
		case keyFixedFees:
			o.fixedFees, emptyFees, err = fixedFees(w)
		case keyPlanBillingCapHours:
			o.planBillingCapHours, zeroCap, err = planBillingCapHours(w)
		case keyNodeCount:
			o.nodeCount, err = nodeCount(w)
		case keyMinimumStorageGiB:
			o.minimumStorageGiB, zeroMinimum, err = minimumStorageGiB(w)
		}

		return err
	})
	if err != nil {
		return offering{}, err
	}

	if emptyFees != nil {
		return offering{}, emptyFees
	}

	if zeroCap != nil {
		return offering{}, zeroCap
	}

	if zeroMinimum != nil {
		return offering{}, zeroMinimum
	}

	if globalFalse != "" {
		return offering{}, fmt.Errorf("%w: offering %s: %s is false, want true (leave the key out for a regional offering)",
			ErrDecode, text.Quote(o.name), globalFalse)
	}

	return o, nil
}

// global reads the next value: a boolean, whether the offering is global
// (PRD #581). For false it returns, besides the value, where the value was read
// (its quoted path and position), so the caller refuses it once the offering's
// object is read, naming the offering: "regional" has one spelling, the key
// left out. null is refused as a value of the wrong type.
func global(w *jsondoc.Walker) (value bool, falseAt string, err error) {
	path, at := w.Path(), w.Position()

	value, err = w.Bool()
	if err != nil {
		return false, "", err
	}

	if !value {
		falseAt = text.Quote(path) + " at " + at
	}

	return value, falseAt, nil
}

// planBillingCapHours reads the next value: an integer, the most hours a month
// the offering bills one instance of one of its plans (ADR 0029). For 0 it
// returns, besides the value, the ErrDecode error that refuses it, so
// "uncapped" has one spelling (the key left out); the caller reports that error
// once the offering's object has been read, as it does an empty fixedFees. A
// negative value or one above catalog.MaxBillingCapHours is returned: that is
// catalog.New's rule.
func planBillingCapHours(w *jsondoc.Walker) (hours int64, zero, err error) {
	path, at := w.Path(), w.Position()

	hours, err = integer(w)
	if err != nil {
		return 0, nil, err
	}

	if hours == 0 {
		zero = fmt.Errorf("%w: %s at %s is 0, want 1 to %d (leave the key out for no cap)",
			ErrDecode, text.Quote(path), at, catalog.MaxBillingCapHours)
	}

	return hours, zero, nil
}

// nodeCount reads the next value: an object with exactly the integer keys min
// and max, both required, the node count the offering bills (ADR 0055). Their
// ranges, and whether the offering's categories count nodes, are catalog.New's
// rules.
func nodeCount(w *jsondoc.Walker) (catalog.NodeCount, error) {
	var n catalog.NodeCount

	err := w.Object(nodeCountKeys, func(key string) error {
		var err error

		switch key {
		case keyMin:
			n.Min, err = integer(w)
		case keyMax:
			n.Max, err = integer(w)
		}

		return err
	})
	if err != nil {
		return catalog.NodeCount{}, err
	}

	return n, nil
}

// minimumStorageGiB reads the next value: an integer, the fewest GiB the
// offering bills one instance for, or a plan is sold with (ADR 0055, amended
// by issue #817). For 0 it returns, besides the
// value, the ErrDecode error that refuses it, so "no minimum" has one spelling
// (the key left out); the caller reports that error once the offering's object
// has been read, as it does a 0 cap. A negative value or one above
// catalog.MaxIncludedStorageGiB is returned: that is catalog.New's rule.
func minimumStorageGiB(w *jsondoc.Walker) (gib int64, zero, err error) {
	path, at := w.Path(), w.Position()

	raw, err := w.Raw()
	if err != nil {
		return 0, nil, err
	}

	return minimumStorageText(path, at, raw)
}

// minimumStorageText checks raw, the JSON text of a minimumStorageGiB value at
// path that starts at at, as minimumStorageGiB does.
func minimumStorageText(path, at string, raw []byte) (gib int64, zero, err error) {
	gib, err = integerText(path, at, raw)
	if err != nil {
		return 0, nil, err
	}

	if gib == 0 {
		zero = fmt.Errorf("%w: %s at %s is 0, want at least 1 (leave the key out for no minimum)",
			ErrDecode, text.Quote(path), at)
	}

	return gib, zero, nil
}

// fixedFees reads the next value: an array of price objects, an offering's
// fixed fees (ADR 0026). For an empty array it returns, besides the empty
// list, the ErrDecode error that refuses it, so "no fee" has one spelling (the
// key left out); the caller reports that error once the offering's object has
// been read, so a repeated or unknown key in it is reported first.
func fixedFees(w *jsondoc.Walker) (values []catalog.Price, empty, err error) {
	path, at := w.Path(), w.Position()

	values, err = prices(w)
	if err != nil {
		return nil, nil, err
	}

	if len(values) == 0 {
		empty = fmt.Errorf("%w: %s at %s is an empty array, want at least one fee (leave the key out for none)",
			ErrDecode, text.Quote(path), at)
	}

	return values, empty, nil
}

// plans reads the next value: an array of plan objects, each with every key of
// planKeys. An empty array is an empty, non-nil list.
func plans(w *jsondoc.Walker) ([]catalog.Plan, error) {
	values := []catalog.Plan{}

	err := w.Array("an array of objects", func(int) error {
		p, err := readPlan(w)
		values = append(values, p)

		return err
	})
	if err != nil {
		return nil, err
	}

	return values, nil
}

// readPlan reads the next value: a plan object. Its numbers are read from their
// JSON text (number.go); their ranges are checked by catalog.New.
func readPlan(w *jsondoc.Walker) (catalog.Plan, error) {
	var (
		p catalog.Plan
		// minimum is the minimumStorageGiB value as read, checked once the
		// object is read, so its error names the plan whatever the key order.
		minimum *rawValue
	)

	err := w.Object(planKeys, func(key string) error {
		var err error

		switch key {
		case keyName:
			p.Name, err = w.String()
		case keyVCPUs:
			p.VCPUs, err = givenVCPUs(w)
		case keyMemoryGiB:
			p.MemoryMilliGiB, err = givenMemory(w)
		case keyStorageGiB:
			p.IncludedStorageGiB, err = integer(w)
		case keyMinimumStorageGiB:
			minimum, err = readRaw(w)
		case keyPrices:
			p.Prices, err = prices(w)
		}

		return err
	})
	if err != nil {
		return catalog.Plan{}, err
	}

	if minimum != nil {
		// A snapshot may hold many plans with this key (ADR 0055, amended by
		// issue #817): the error names the one whose value is refused.
		gib, zero, err := minimumStorageText(minimum.path, minimum.at, minimum.raw)
		if err == nil {
			err = zero
		}

		if err != nil {
			return catalog.Plan{}, fmt.Errorf("plan %s: %w", text.Quote(p.Name), err)
		}

		p.MinimumStorageGiB = gib
	}

	return p, nil
}

// rawValue is a value read whole, with where it was read, to be checked later.
type rawValue struct {
	path, at string
	raw      []byte
}

// readRaw reads the next value whole and returns it with its path and
// position.
func readRaw(w *jsondoc.Walker) (*rawValue, error) {
	path, at := w.Path(), w.Position()

	raw, err := w.Raw()
	if err != nil {
		return nil, err
	}

	return &rawValue{path: path, at: at, raw: raw}, nil
}

// prices reads the next value: an array of price objects, each with every key
// of priceKeys. An empty array is an empty, non-nil list.
func prices(w *jsondoc.Walker) ([]catalog.Price, error) {
	values := []catalog.Price{}

	err := w.Array("an array of objects", func(int) error {
		p, err := readPrice(w)
		values = append(values, p)

		return err
	})
	if err != nil {
		return nil, err
	}

	return values, nil
}

// readPrice reads the next value: a price object. Its amount is read from its
// JSON text (number.go); its range and currency are checked by catalog.New.
func readPrice(w *jsondoc.Walker) (catalog.Price, error) {
	var p catalog.Price

	err := w.Object(priceKeys, func(key string) error {
		var err error

		switch key {
		case keyAmount:
			var amount int64

			amount, err = exactDecimal(w, amountDigits)
			p.Amount = catalog.Amount(amount)
		case keyCurrency:
			p.Currency, err = w.String()
		case keyRegions:
			p.Regions, err = list[string](w)
		}

		return err
	})
	if err != nil {
		return catalog.Price{}, err
	}

	return p, nil
}
