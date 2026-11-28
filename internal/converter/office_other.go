//go:build !windows

package converter

import "github.com/apkgap/gconverter/internal/domain"

// newOfficeEngine off Windows: the COM surface does not exist, so ONLY the LibreOffice fallback
// is considered (docs/00 §7.2). When soffice is absent the converter fails jobs with the exact
// legacy per-app resource strings via officeConverter.Prepare.
func newOfficeEngine(reg *Registry) officeEngine {
	if s := newSofficeEngine(reg); s != nil {
		return s
	}
	return nil
}

// officeRegistryProbe has no meaning off Windows; kept for symbol symmetry of tests.
func officeRegistryProbe(_ domain.OfficeApplication) bool { return false }
