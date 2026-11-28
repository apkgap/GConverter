//go:build windows

package converter

import (
	"context"
	"fmt"
	"unsafe"

	"github.com/apkgap/gconverter/internal/domain"
	"golang.org/x/sys/windows"
)

// officeCOMEngine drives Microsoft Office through IDispatch on an STA thread, replacing the
// legacy NetOffice typed wrappers one dispInvoke at a time (docs/01 §4.4 per-application table):
//
//	Word       Word.Application  Visible=false; Documents.Open(path, Missing, true);
//	                             ComputeStatistics(wdStatisticPages=2);
//	                             ExportAsFixedFormat(out, wdExportFormatPDF=17, false,
//	                               wdExportOptimizeForPrint=2, wdExportAllDocument=0, 1, 1,
//	                               wdExportDocumentContent=0, true, true,
//	                               wdExportCreateHeadingBookmarks=2, true);
//	                             Close(wdDoNotSaveChanges=0)
//	Excel      Excel.Application Visible=false; Workbooks.Open(path, Missing, true);
//	                             Sheets[i].PageSetup.Pages.Count SUMMED (deviation 1 — the
//	                             legacy ASSIGNED per iteration, counting only the last sheet);
//	                             ExportAsFixedFormat(xlTypePDF=0, out); Close(false)
//	PowerPoint PowerPoint.Application (no Visible); Presentations.Open(path, msoTrue, msoFalse,
//	                             msoFalse); Slides.Count; ExportAsFixedFormat(out,
//	                             ppFixedFormatTypePDF=2); Close()
type officeCOMEngine struct{}

func (officeCOMEngine) preExported() bool { return false }

func (e officeCOMEngine) available(app domain.OfficeApplication) bool {
	return officeRegistryProbe(app)
}

func (e officeCOMEngine) pageCount(ctx context.Context, app domain.OfficeApplication, inputPath string) (int, error) {
	count := 0
	err := lockCOMThread(func() error {
		d, err := openOfficeApp(app)
		if err != nil {
			return err
		}
		defer d.release()
		doc, err := openOfficeDocument(app, d, inputPath)
		if err != nil {
			return err
		}
		defer closeOfficeDocument(app, doc)
		count, err = officePageCount(app, doc)
		return err
	})
	if err != nil {
		return 0, err
	}
	if count <= 0 {
		return 1, nil
	}
	return count, nil
}

func (e officeCOMEngine) exportPDF(ctx context.Context, app domain.OfficeApplication, inputPath, outPath string) error {
	return lockCOMThread(func() error {
		d, err := openOfficeApp(app)
		if err != nil {
			return fmt.Errorf("%w: %v", errOfficeLoadFailed, err)
		}
		defer d.release()
		doc, err := openOfficeDocument(app, d, inputPath)
		if err != nil {
			return fmt.Errorf("%w: %v", errOfficeLoadFailed, err)
		}
		defer closeOfficeDocument(app, doc)
		return officeExportPDF(app, doc, outPath)
	})
}

// progIDFor maps the application enum to its ProgID (the COM equivalent of
// NetOffice.{Word,Excel,PowerPoint}Api.Application()).
func progIDFor(app domain.OfficeApplication) string {
	switch app {
	case domain.OfficeWord:
		return "Word.Application"
	case domain.OfficeExcel:
		return "Excel.Application"
	case domain.OfficePowerPoint:
		return "PowerPoint.Application"
	}
	return ""
}

func openOfficeApp(app domain.OfficeApplication) (*disp, error) {
	progID := progIDFor(app)
	if progID == "" {
		return nil, fmt.Errorf("%s", ErrorMicrosoftOfficeIsNotAvailable)
	}
	d, err := createInstance(progID)
	if err != nil {
		return nil, err
	}
	// Visible=false for Word and Excel (Word.cs:162-165, Excel.cs:159-162); PowerPoint does
	// NOT set Visible in the legacy (PowerPoint.cs:147) — reproduced exactly.
	if app == domain.OfficeWord || app == domain.OfficeExcel {
		if err := d.put("Visible", vBool(false)); err != nil {
			d.release()
			return nil, err
		}
	}
	return d, nil
}

// openOfficeDocument reproduces each legacy open call, readOnly flag included.
func openOfficeDocument(app domain.OfficeApplication, appDisp *disp, inputPath string) (*disp, error) {
	switch app {
	case domain.OfficeWord:
		docsV, err := appDisp.get("Documents")
		if err != nil {
			return nil, err
		}
		docs := docsV.asDisp()
		if docs == nil {
			return nil, fmt.Errorf("Word.Documents unavailable")
		}
		defer docs.release()
		// Documents.Open(InputFilePath, Missing, readOnly:true)
		openV, err := docs.call("Open", vStr(inputPath), vMissing(), vBool(true))
		if err != nil {
			return nil, err
		}
		doc := openV.asDisp()
		if doc == nil {
			return nil, fmt.Errorf("%w: Word.Documents.Open returned nothing", errOfficeLoadFailed)
		}
		return doc, nil

	case domain.OfficeExcel:
		booksV, err := appDisp.get("Workbooks")
		if err != nil {
			return nil, err
		}
		books := booksV.asDisp()
		if books == nil {
			return nil, fmt.Errorf("Excel.Workbooks unavailable")
		}
		defer books.release()
		openV, err := books.call("Open", vStr(inputPath), vMissing(), vBool(true))
		if err != nil {
			return nil, err
		}
		wb := openV.asDisp()
		if wb == nil {
			return nil, fmt.Errorf("%w: Excel.Workbooks.Open returned nothing", errOfficeLoadFailed)
		}
		return wb, nil

	case domain.OfficePowerPoint:
		presV, err := appDisp.get("Presentations")
		if err != nil {
			return nil, err
		}
		pres := presV.asDisp()
		if pres == nil {
			return nil, fmt.Errorf("PowerPoint.Presentations unavailable")
		}
		defer pres.release()
		// Open(path, ReadOnly:=msoTrue(-1), Untitled:=msoFalse(0), WithWindow:=msoFalse(0))
		openV, err := pres.call("Open", vStr(inputPath), vI4(-1), vI4(0), vI4(0))
		if err != nil {
			return nil, err
		}
		p := openV.asDisp()
		if p == nil {
			return nil, fmt.Errorf("%w: PowerPoint.Presentations.Open returned nothing", errOfficeLoadFailed)
		}
		return p, nil
	}
	return nil, fmt.Errorf("%s", ErrorMicrosoftOfficeIsNotAvailable)
}

// officePageCount implements the per-app GetOutputFilesCount.
func officePageCount(app domain.OfficeApplication, doc *disp) (int, error) {
	switch app {
	case domain.OfficeWord:
		// ComputeStatistics(wdStatisticPages = 2) — one output per PAGE (Word.cs:45-47).
		v, err := doc.call("ComputeStatistics", vI4(2))
		if err != nil {
			return 0, err
		}
		return int(v.asInt()), nil

	case domain.OfficeExcel:
		// Legacy (Excel.cs:45-55): loop over sheets, `pagesCount = worksheet.PageSetup.Pages.Count`
		// ASSIGNED each iteration → only the LAST worksheet's page count ever wins (flagged bug,
		// docs/01 §6 item 5). DEVIATION 1: the Go port SUMS across sheets, as the brief orders.
		sheetsV, err := doc.get("Sheets")
		if err != nil {
			return 0, err
		}
		sheets := sheetsV.asDisp()
		if sheets == nil {
			return 0, fmt.Errorf("Excel.Sheets unavailable")
		}
		defer sheets.release()
		countV, err := sheets.get("Count")
		if err != nil {
			return 0, err
		}
		total := 0
		n := int(countV.asInt())
		for i := 1; i <= n; i++ {
			itemV, err := sheets.call("Item", vI4(int32(i)))
			if err != nil {
				continue // a hidden chart sheet without PageSetup: skip, like the cast failure path
			}
			sheet := itemV.asDisp()
			if sheet == nil {
				continue
			}
			pages, err := sheetPages(sheet)
			sheet.release()
			if err != nil {
				continue
			}
			total += pages
		}
		if total <= 0 {
			return 1, nil
		}
		return total, nil

	case domain.OfficePowerPoint:
		// Slides.Count — one output per SLIDE (PowerPoint.cs:45-46).
		slidesV, err := doc.get("Slides")
		if err != nil {
			return 0, err
		}
		slides := slidesV.asDisp()
		if slides == nil {
			return 0, fmt.Errorf("PowerPoint.Slides unavailable")
		}
		defer slides.release()
		countV, err := slides.get("Count")
		if err != nil {
			return 0, err
		}
		return int(countV.asInt()), nil
	}
	return 1, nil
}

// sheetPages walks Worksheet.PageSetup.Pages.Count.
func sheetPages(sheet *disp) (int, error) {
	psV, err := sheet.get("PageSetup")
	if err != nil {
		return 0, err
	}
	ps := psV.asDisp()
	if ps == nil {
		return 0, fmt.Errorf("no PageSetup")
	}
	defer ps.release()
	pagesV, err := ps.get("Pages")
	if err != nil {
		return 0, err
	}
	pages := pagesV.asDisp()
	if pages == nil {
		return 0, fmt.Errorf("no Pages")
	}
	defer pages.release()
	countV, err := pages.get("Count")
	if err != nil {
		return 0, err
	}
	return int(countV.asInt()), nil
}

// officeExportPDF applies the exact legacy ExportAsFixedFormat call shape per application.
func officeExportPDF(app domain.OfficeApplication, doc *disp, outPath string) error {
	switch app {
	case domain.OfficeWord:
		_, err := doc.call("ExportAsFixedFormat",
			vStr(outPath), // wdExportFormatPDF
			vI4(17),       // wdExportFormatPDF type
			vBool(false),  // open after export
			vI4(2),        // wdExportOptimizeForPrint
			vI4(0),        // wdExportAllDocument
			vI4(1),        // from page
			vI4(1),        // to page
			vI4(0),        // wdExportDocumentContent
			vBool(true),   // include doc properties
			vBool(true),   // use a subset of fonts
			vI4(2),        // wdExportCreateHeadingBookmarks
			vBool(true))   // export figure as image (modern flag)
		return err

	case domain.OfficeExcel:
		_, err := doc.call("ExportAsFixedFormat", vI4(0), vStr(outPath)) // xlTypePDF
		return err

	case domain.OfficePowerPoint:
		_, err := doc.call("ExportAsFixedFormat", vStr(outPath), vI4(2)) // ppFixedFormatTypePDF
		return err
	}
	return fmt.Errorf("%s", ErrorMicrosoftOfficeIsNotAvailable)
}

// closeOfficeDocument mirrors the three legacy close calls (never saves).
func closeOfficeDocument(app domain.OfficeApplication, doc *disp) {
	if doc == nil {
		return
	}
	switch app {
	case domain.OfficeWord:
		_, _ = doc.call("Close", vI4(0)) // wdDoNotSaveChanges
	case domain.OfficeExcel:
		_, _ = doc.call("Close", vBool(false))
	case domain.OfficePowerPoint:
		_, _ = doc.call("Close")
	}
	doc.release()
}

// officeRegistryProbe reproduces Helpers.IsMicrosoftOfficeApplicationAvailable (Helpers.cs:275-319):
// Software\Microsoft\Windows\CurrentVersion\App Paths\{winword|excel|powerpnt}.exe, HKCU FIRST,
// then HKLM; a non-empty default value means available.
func officeRegistryProbe(app domain.OfficeApplication) bool {
	var exe string
	switch app {
	case domain.OfficeWord:
		exe = "winword.exe"
	case domain.OfficeExcel:
		exe = "excel.exe"
	case domain.OfficePowerPoint:
		exe = "powerpnt.exe"
	default:
		return false
	}
	path := `Software\Microsoft\Windows\CurrentVersion\App Paths\` + exe
	return registryValueNonEmpty(windows.HKEY_CURRENT_USER, path) ||
		registryValueNonEmpty(windows.HKEY_LOCAL_MACHINE, path)
}

func registryValueNonEmpty(root windows.Handle, path string) bool {
	var key windows.Handle
	err := windows.RegOpenKeyEx(root, windows.StringToUTF16Ptr(path), 0, windows.KEY_READ|windows.KEY_WOW64_64KEY, &key)
	if err != nil {
		return false
	}
	defer windows.RegCloseKey(key)
	buf := make([]uint16, 512)
	size := uint32(len(buf) * 2)
	typ := uint32(0)
	err = windows.RegQueryValueEx(key, nil, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &size)
	if err != nil {
		return false
	}
	val := windows.UTF16ToString(buf[:size/2])
	if val == "" {
		return false
	}
	return fileExists(val)
}

// newOfficeEngine picks the automation backend: Microsoft Office via COM when the App Paths
// probe succeeds, else the LibreOffice soffice fallback (docs/00 §7.2 chain), else nil (the
// converter then fails with the exact per-app resource text).
func newOfficeEngine(reg *Registry) officeEngine {
	probe := func(app domain.OfficeApplication) bool { return officeCOMEngine{}.available(app) }
	allApps := probe(domain.OfficeWord) || probe(domain.OfficeExcel) || probe(domain.OfficePowerPoint)
	if allApps {
		return officeCOMEngine{}
	}
	soffice := newSofficeEngine(reg)
	if soffice != nil {
		return soffice
	}
	return nil
}
