package service

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"

	"agents-dao-platform/model"
)

// XlsxGenerator génère un classeur Excel (.xlsx) natif conforme OpenXML (ECMA-376)
type XlsxGenerator struct{}

func NewXlsxGenerator() *XlsxGenerator {
	return &XlsxGenerator{}
}

// GenerateFinancialExcel crée le fichier .xlsx contenant DQE, BPU et Récapitulatif
func (g *XlsxGenerator) GenerateFinancialExcel(project *model.Project, company *model.CompanyProfile, data *model.FinancialOfferData) ([]byte, error) {
	buf := new(bytes.Buffer)
	zipWriter := zip.NewWriter(buf)

	// 1. [Content_Types].xml
	if err := addZipEntry(zipWriter, "[Content_Types].xml", getXlsxContentTypesXML()); err != nil {
		return nil, err
	}

	// 2. _rels/.rels
	if err := addZipEntry(zipWriter, "_rels/.rels", getXlsxRootRelsXML()); err != nil {
		return nil, err
	}

	// 3. xl/_rels/workbook.xml.rels
	if err := addZipEntry(zipWriter, "xl/_rels/workbook.xml.rels", getXlsxWorkbookRelsXML()); err != nil {
		return nil, err
	}

	// 4. xl/workbook.xml
	if err := addZipEntry(zipWriter, "xl/workbook.xml", getXlsxWorkbookXML()); err != nil {
		return nil, err
	}

	// 5. xl/styles.xml
	if err := addZipEntry(zipWriter, "xl/styles.xml", getXlsxStylesXML()); err != nil {
		return nil, err
	}

	// 6. xl/worksheets/sheet1.xml (DQE)
	dqeXML := buildDQESheetXML(project, company, data)
	if err := addZipEntry(zipWriter, "xl/worksheets/sheet1.xml", dqeXML); err != nil {
		return nil, err
	}

	// 7. xl/worksheets/sheet2.xml (BPU)
	bpuXML := buildBPUSheetXML(project, company, data)
	if err := addZipEntry(zipWriter, "xl/worksheets/sheet2.xml", bpuXML); err != nil {
		return nil, err
	}

	// 8. xl/worksheets/sheet3.xml (RECAPITULATIF)
	recapXML := buildRecapSheetXML(project, company, data)
	if err := addZipEntry(zipWriter, "xl/worksheets/sheet3.xml", recapXML); err != nil {
		return nil, err
	}

	if err := zipWriter.Close(); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

func addZipEntry(w *zip.Writer, name string, content string) error {
	f, err := w.Create(name)
	if err != nil {
		return err
	}
	_, err = f.Write([]byte(content))
	return err
}

func escapeXlsx(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "\"", "&quot;")
	s = strings.ReplaceAll(s, "'", "&apos;")
	return s
}

// -------------------------------------------------------------
// XML Packaging Standards (OpenXML SpreadsheetML)
// -------------------------------------------------------------

func getXlsxContentTypesXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
  <Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
  <Override PartName="/xl/worksheets/sheet2.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
  <Override PartName="/xl/worksheets/sheet3.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
  <Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>
</Types>`
}

func getXlsxRootRelsXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`
}

func getXlsxWorkbookRelsXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet2.xml"/>
  <Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet3.xml"/>
  <Relationship Id="rId4" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`
}

func getXlsxWorkbookXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="DQE - Devis Estimatif" sheetId="1" r:id="rId1"/>
    <sheet name="BPU - Bordereau des Prix" sheetId="2" r:id="rId2"/>
    <sheet name="RECAPITULATIF GENERAL" sheetId="3" r:id="rId3"/>
  </sheets>
</workbook>`
}

// getXlsxStylesXML configure les polices, couleurs et formats monétaires
// Style indices:
// 0: default
// 1: title (14pt bold navy)
// 2: subtitle (10pt italic slate)
// 3: table header (10pt bold white, dark navy bg)
// 4: chapter header (10pt bold, light indigo bg, borders)
// 5: data text (10pt regular, borders)
// 6: data center (10pt regular center, borders)
// 7: data number quantity (10pt right, format #,##0.00, borders)
// 8: data currency price (10pt right bold, format #,##0 "FCFA", borders)
// 9: subtotal row (10pt bold, light gray bg, borders, currency format)
// 10: grand total (11pt bold white, dark navy bg, currency format)
func getXlsxStylesXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <numFmts count="2">
    <numFmt numFmtId="164" formatCode="#,##0.00"/>
    <numFmt numFmtId="165" formatCode="#,##0\ &quot;FCFA&quot;"/>
  </numFmts>
  <fonts count="6">
    <font><sz val="10"/><name val="Calibri"/></font>
    <font><b/><sz val="14"/><color rgb="FF1E293B"/><name val="Calibri"/></font>
    <font><i/><sz val="10"/><color rgb="FF64748B"/><name val="Calibri"/></font>
    <font><b/><sz val="10"/><color rgb="FFFFFFFF"/><name val="Calibri"/></font>
    <font><b/><sz val="10"/><color rgb="FF1E1B4B"/><name val="Calibri"/></font>
    <font><b/><sz val="11"/><color rgb="FFFFFFFF"/><name val="Calibri"/></font>
  </fonts>
  <fills count="6">
    <fill><patternFill patternType="none"/></fill>
    <fill><patternFill patternType="gray125"/></fill>
    <fill><patternFill patternType="solid"><fgColor rgb="FF1E293B"/></patternFill></fill>
    <fill><patternFill patternType="solid"><fgColor rgb="FFE0E7FF"/></patternFill></fill>
    <fill><patternFill patternType="solid"><fgColor rgb="FFF1F5F9"/></patternFill></fill>
    <fill><patternFill patternType="solid"><fgColor rgb="FF0F172A"/></patternFill></fill>
  </fills>
  <borders count="3">
    <border><left/><right/><top/><bottom/><diagonal/></border>
    <border>
      <left style="thin"><color rgb="FFCBD5E1"/></left>
      <right style="thin"><color rgb="FFCBD5E1"/></right>
      <top style="thin"><color rgb="FFCBD5E1"/></top>
      <bottom style="thin"><color rgb="FFCBD5E1"/></bottom>
    </border>
    <border>
      <left style="medium"><color rgb="FF0F172A"/></left>
      <right style="medium"><color rgb="FF0F172A"/></right>
      <top style="medium"><color rgb="FF0F172A"/></top>
      <bottom style="double"><color rgb="FF0F172A"/></bottom>
    </border>
  </borders>
  <cellStyleXfs count="1">
    <xf numFmtId="0" fontId="0" fillId="0" borderId="0"/>
  </cellStyleXfs>
  <cellXfs count="11">
    <xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>
    <xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/>
    <xf numFmtId="0" fontId="2" fillId="0" borderId="0" xfId="0" applyFont="1"/>
    <xf numFmtId="0" fontId="3" fillId="2" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center" wrapText="1"/></xf>
    <xf numFmtId="0" fontId="4" fillId="3" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>
    <xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>
    <xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>
    <xf numFmtId="164" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyBorder="1" applyAlignment="1"><alignment horizontal="right" vertical="center"/></xf>
    <xf numFmtId="165" fontId="4" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyFont="1" applyBorder="1" applyAlignment="1"><alignment horizontal="right" vertical="center"/></xf>
    <xf numFmtId="165" fontId="4" fillId="4" borderId="1" xfId="0" applyNumberFormat="1" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="right" vertical="center"/></xf>
    <xf numFmtId="165" fontId="5" fillId="5" borderId="2" xfId="0" applyNumberFormat="1" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="right" vertical="center"/></xf>
  </cellXfs>
</styleSheet>`
}

// -------------------------------------------------------------
// Construction de la Feuille 1 : DQE (Devis Quantitatif et Estimatif)
// -------------------------------------------------------------

func buildDQESheetXML(project *model.Project, company *model.CompanyProfile, data *model.FinancialOfferData) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <cols>
    <col min="1" max="1" width="12" customWidth="1"/>
    <col min="2" max="2" width="48" customWidth="1"/>
    <col min="3" max="3" width="10" customWidth="1"/>
    <col min="4" max="4" width="14" customWidth="1"/>
    <col min="5" max="5" width="20" customWidth="1"/>
    <col min="6" max="6" width="24" customWidth="1"/>
  </cols>
  <sheetData>`)

	compNom := "ENTREPRISE SOUMISSIONNAIRE"
	if company != nil && company.Nom != "" {
		compNom = company.Nom
	}
	projTitre := "APPEL D'OFFRES"
	if project != nil && project.Titre != "" {
		projTitre = project.Titre
	}
	daoNum := ""
	if project != nil && project.NumeroDAO != "" {
		daoNum = fmt.Sprintf(" - Réf: %s", project.NumeroDAO)
	}

	row := 1
	// Ligne 1 : Titre Entreprise
	sb.WriteString(fmt.Sprintf(`<row r="%d"><c r="A%d" s="1" t="inlineStr"><is><t>%s</t></is></c></row>`, row, row, escapeXlsx(compNom)))
	row++

	// Ligne 2 : Objet du Marché
	sb.WriteString(fmt.Sprintf(`<row r="%d"><c r="A%d" s="2" t="inlineStr"><is><t>%s%s</t></is></c></row>`, row, row, escapeXlsx(projTitre), escapeXlsx(daoNum)))
	row++

	// Ligne 3 : Titre du Document
	sb.WriteString(fmt.Sprintf(`<row r="%d"><c r="A%d" s="1" t="inlineStr"><is><t>CADRE DU DEVIS QUANTITATIF ET ESTIMATIF (DQE)</t></is></c></row>`, row, row))
	row++

	// Ligne 4 : Espace vide
	row++

	// Ligne 5 : En-têtes de colonnes
	sb.WriteString(fmt.Sprintf(`<row r="%d" ht="26" customHeight="1">
    <c r="A%d" s="3" t="inlineStr"><is><t>N° PRIX</t></is></c>
    <c r="B%d" s="3" t="inlineStr"><is><t>DESIGNATION DES TRAVAUX</t></is></c>
    <c r="C%d" s="3" t="inlineStr"><is><t>UNITE</t></is></c>
    <c r="D%d" s="3" t="inlineStr"><is><t>QUANTITE</t></is></c>
    <c r="E%d" s="3" t="inlineStr"><is><t>PRIX UNITAIRE (HT)</t></is></c>
    <c r="F%d" s="3" t="inlineStr"><is><t>MONTANT TOTAL (HT)</t></is></c>
  </row>`, row, row, row, row, row, row, row))
	row++

	var chapterSubtotalCells []string

	for chapIdx, chap := range data.Chapitres {
		chapNum := chap.Numero
		if chapNum == "" {
			chapNum = fmt.Sprintf("CHAPITRE %d", chapIdx+1)
		}
		chapLabel := fmt.Sprintf("%s : %s", chapNum, chap.Titre)

		// Ligne de Chapitre
		sb.WriteString(fmt.Sprintf(`<row r="%d" ht="20" customHeight="1">
      <c r="A%d" s="4" t="inlineStr"><is><t>%s</t></is></c>
      <c r="B%d" s="4" t="inlineStr"><is><t>%s</t></is></c>
      <c r="C%d" s="4"/>
      <c r="D%d" s="4"/>
      <c r="E%d" s="4"/>
      <c r="F%d" s="4"/>
    </row>`, row, row, escapeXlsx(chapNum), row, escapeXlsx(chapLabel), row, row, row, row))
		row++

		firstItemRow := row
		for _, item := range chap.Items {
			numPrix := item.NumeroPrix
			if numPrix == "" {
				numPrix = "-"
			}
			unit := item.Unite
			if unit == "" {
				unit = "u"
			}

			// Ligne de travail avec Formule Excel : F{row} = D{row} * E{row}
			sb.WriteString(fmt.Sprintf(`<row r="%d">
        <c r="A%d" s="6" t="inlineStr"><is><t>%s</t></is></c>
        <c r="B%d" s="5" t="inlineStr"><is><t>%s</t></is></c>
        <c r="C%d" s="6" t="inlineStr"><is><t>%s</t></is></c>
        <c r="D%d" s="7"><v>%.2f</v></c>
        <c r="E%d" s="8"><v>%.0f</v></c>
        <c r="F%d" s="8"><f>D%d*E%d</f><v>%.0f</v></c>
      </row>`, row, row, escapeXlsx(numPrix), row, escapeXlsx(item.Designation), row, escapeXlsx(unit), row, item.Quantite, row, item.PrixUnitaire, row, row, row, item.PrixTotalHT))
			row++
		}
		lastItemRow := row - 1

		// Ligne Sous-total du Chapitre avec Formule Excel = SOMME(F{first}:F{last})
		subtotalCell := fmt.Sprintf("F%d", row)
		chapterSubtotalCells = append(chapterSubtotalCells, subtotalCell)

		if lastItemRow >= firstItemRow {
			sb.WriteString(fmt.Sprintf(`<row r="%d" ht="20" customHeight="1">
        <c r="A%d" s="9"/>
        <c r="B%d" s="9" t="inlineStr"><is><t>SOUS-TOTAL %s</t></is></c>
        <c r="C%d" s="9"/>
        <c r="D%d" s="9"/>
        <c r="E%d" s="9"/>
        <c r="F%d" s="9"><f>SUM(F%d:F%d)</f><v>%.0f</v></c>
      </row>`, row, row, row, escapeXlsx(chapNum), row, row, row, row, firstItemRow, lastItemRow, chap.TotalChapitreHT))
		} else {
			sb.WriteString(fmt.Sprintf(`<row r="%d" ht="20" customHeight="1">
        <c r="A%d" s="9"/>
        <c r="B%d" s="9" t="inlineStr"><is><t>SOUS-TOTAL %s</t></is></c>
        <c r="C%d" s="9"/>
        <c r="D%d" s="9"/>
        <c r="E%d" s="9"/>
        <c r="F%d" s="9"><v>%.0f</v></c>
      </row>`, row, row, row, escapeXlsx(chapNum), row, row, row, row, chap.TotalChapitreHT))
		}
		row++
	}

	// Ligne vide
	row++

	// Bloc des Totaux Généraux
	totalHTFormula := "0"
	if len(chapterSubtotalCells) > 0 {
		totalHTFormula = strings.Join(chapterSubtotalCells, "+")
	}

	// 1. Total Général Hors Taxes (HT)
	htRow := row
	sb.WriteString(fmt.Sprintf(`<row r="%d" ht="22" customHeight="1">
    <c r="A%d" s="10"/>
    <c r="B%d" s="10" t="inlineStr"><is><t>TOTAL GENERAL HORS TAXES (HT)</t></is></c>
    <c r="C%d" s="10"/>
    <c r="D%d" s="10"/>
    <c r="E%d" s="10"/>
    <c r="F%d" s="10"><f>%s</f><v>%.0f</v></c>
  </row>`, row, row, row, row, row, row, row, totalHTFormula, data.TotalHT))
	row++

	// 2. TVA 18%
	tvaRow := row
	sb.WriteString(fmt.Sprintf(`<row r="%d" ht="20" customHeight="1">
    <c r="A%d" s="9"/>
    <c r="B%d" s="9" t="inlineStr"><is><t>TVA (%.1f%%)</t></is></c>
    <c r="C%d" s="9"/>
    <c r="D%d" s="9"/>
    <c r="E%d" s="9"/>
    <c r="F%d" s="9"><f>F%d*%.2f</f><v>%.0f</v></c>
  </row>`, row, row, row, data.TauxTVA, row, row, row, row, htRow, data.TauxTVA/100.0, data.TotalTVA))
	row++

	// 3. Total Général Toutes Taxes Comprises (TTC)
	sb.WriteString(fmt.Sprintf(`<row r="%d" ht="24" customHeight="1">
    <c r="A%d" s="10"/>
    <c r="B%d" s="10" t="inlineStr"><is><t>TOTAL GENERAL TOUTES TAXES COMPRISES (TTC)</t></is></c>
    <c r="C%d" s="10"/>
    <c r="D%d" s="10"/>
    <c r="E%d" s="10"/>
    <c r="F%d" s="10"><f>F%d+F%d</f><v>%.0f</v></c>
  </row>`, row, row, row, row, row, row, row, htRow, tvaRow, data.TotalTTC))
	row++

	sb.WriteString(`</sheetData></worksheet>`)
	return sb.String()
}

// -------------------------------------------------------------
// Construction de la Feuille 2 : BPU (Bordereau des Prix Unitaires)
// -------------------------------------------------------------

func buildBPUSheetXML(project *model.Project, company *model.CompanyProfile, data *model.FinancialOfferData) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <cols>
    <col min="1" max="1" width="12" customWidth="1"/>
    <col min="2" max="2" width="45" customWidth="1"/>
    <col min="3" max="3" width="10" customWidth="1"/>
    <col min="4" max="4" width="22" customWidth="1"/>
    <col min="5" max="5" width="45" customWidth="1"/>
  </cols>
  <sheetData>`)

	compNom := "ENTREPRISE SOUMISSIONNAIRE"
	if company != nil && company.Nom != "" {
		compNom = company.Nom
	}
	projTitre := "APPEL D'OFFRES"
	if project != nil && project.Titre != "" {
		projTitre = project.Titre
	}

	row := 1
	sb.WriteString(fmt.Sprintf(`<row r="%d"><c r="A%d" s="1" t="inlineStr"><is><t>%s</t></is></c></row>`, row, row, escapeXlsx(compNom)))
	row++
	sb.WriteString(fmt.Sprintf(`<row r="%d"><c r="A%d" s="2" t="inlineStr"><is><t>%s</t></is></c></row>`, row, row, escapeXlsx(projTitre)))
	row++
	sb.WriteString(fmt.Sprintf(`<row r="%d"><c r="A%d" s="1" t="inlineStr"><is><t>BORDEREAU DES PRIX UNITAIRES (BPU)</t></is></c></row>`, row, row))
	row++
	row++ // vide

	// En-têtes
	sb.WriteString(fmt.Sprintf(`<row r="%d" ht="26" customHeight="1">
    <c r="A%d" s="3" t="inlineStr"><is><t>N° PRIX</t></is></c>
    <c r="B%d" s="3" t="inlineStr"><is><t>DESIGNATION DES TRAVAUX</t></is></c>
    <c r="C%d" s="3" t="inlineStr"><is><t>UNITE</t></is></c>
    <c r="D%d" s="3" t="inlineStr"><is><t>PRIX UNITAIRE (EN CHIFFRES HT)</t></is></c>
    <c r="E%d" s="3" t="inlineStr"><is><t>PRIX UNITAIRE (EN TOUTES LETTRES HT)</t></is></c>
  </row>`, row, row, row, row, row, row))
	row++

	for chapIdx, chap := range data.Chapitres {
		chapNum := chap.Numero
		if chapNum == "" {
			chapNum = fmt.Sprintf("CHAPITRE %d", chapIdx+1)
		}
		chapLabel := fmt.Sprintf("%s : %s", chapNum, chap.Titre)

		sb.WriteString(fmt.Sprintf(`<row r="%d" ht="20" customHeight="1">
      <c r="A%d" s="4" t="inlineStr"><is><t>%s</t></is></c>
      <c r="B%d" s="4" t="inlineStr"><is><t>%s</t></is></c>
      <c r="C%d" s="4"/>
      <c r="D%d" s="4"/>
      <c r="E%d" s="4"/>
    </row>`, row, row, escapeXlsx(chapNum), row, escapeXlsx(chapLabel), row, row, row))
		row++

		for _, item := range chap.Items {
			numPrix := item.NumeroPrix
			if numPrix == "" {
				numPrix = "-"
			}
			unit := item.Unite
			if unit == "" {
				unit = "u"
			}
			lettres := item.PrixLettres
			if lettres == "" && item.PrixUnitaire > 0 {
				lettres = NombreEnLettres(int64(item.PrixUnitaire)) + " Francs CFA"
			}

			sb.WriteString(fmt.Sprintf(`<row r="%d">
        <c r="A%d" s="6" t="inlineStr"><is><t>%s</t></is></c>
        <c r="B%d" s="5" t="inlineStr"><is><t>%s</t></is></c>
        <c r="C%d" s="6" t="inlineStr"><is><t>%s</t></is></c>
        <c r="D%d" s="8"><v>%.0f</v></c>
        <c r="E%d" s="5" t="inlineStr"><is><t>%s</t></is></c>
      </row>`, row, row, escapeXlsx(numPrix), row, escapeXlsx(item.Designation), row, escapeXlsx(unit), row, item.PrixUnitaire, row, escapeXlsx(lettres)))
			row++
		}
	}

	sb.WriteString(`</sheetData></worksheet>`)
	return sb.String()
}

// -------------------------------------------------------------
// Construction de la Feuille 3 : RECAPITULATIF GENERAL
// -------------------------------------------------------------

func buildRecapSheetXML(project *model.Project, company *model.CompanyProfile, data *model.FinancialOfferData) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <cols>
    <col min="1" max="1" width="16" customWidth="1"/>
    <col min="2" max="2" width="55" customWidth="1"/>
    <col min="3" max="3" width="28" customWidth="1"/>
  </cols>
  <sheetData>`)

	compNom := "ENTREPRISE SOUMISSIONNAIRE"
	if company != nil && company.Nom != "" {
		compNom = company.Nom
	}
	projTitre := "APPEL D'OFFRES"
	if project != nil && project.Titre != "" {
		projTitre = project.Titre
	}

	row := 1
	sb.WriteString(fmt.Sprintf(`<row r="%d"><c r="A%d" s="1" t="inlineStr"><is><t>%s</t></is></c></row>`, row, row, escapeXlsx(compNom)))
	row++
	sb.WriteString(fmt.Sprintf(`<row r="%d"><c r="A%d" s="2" t="inlineStr"><is><t>%s</t></is></c></row>`, row, row, escapeXlsx(projTitre)))
	row++
	sb.WriteString(fmt.Sprintf(`<row r="%d"><c r="A%d" s="1" t="inlineStr"><is><t>CADRE DU RECAPITULATIF GENERAL DE L'OFFRE FINANCIERE</t></is></c></row>`, row, row))
	row++
	row++ // vide

	// En-têtes
	sb.WriteString(fmt.Sprintf(`<row r="%d" ht="26" customHeight="1">
    <c r="A%d" s="3" t="inlineStr"><is><t>NUMERO</t></is></c>
    <c r="B%d" s="3" t="inlineStr"><is><t>INTITULE DU LOT OU CHAPITRE</t></is></c>
    <c r="C%d" s="3" t="inlineStr"><is><t>MONTANT TOTAL HORS TAXES (FCFA)</t></is></c>
  </row>`, row, row, row, row))
	row++

	firstChapRow := row
	for chapIdx, chap := range data.Chapitres {
		chapNum := chap.Numero
		if chapNum == "" {
			chapNum = fmt.Sprintf("CHAPITRE %d", chapIdx+1)
		}

		sb.WriteString(fmt.Sprintf(`<row r="%d" ht="20" customHeight="1">
      <c r="A%d" s="6" t="inlineStr"><is><t>%s</t></is></c>
      <c r="B%d" s="5" t="inlineStr"><is><t>%s</t></is></c>
      <c r="C%d" s="8"><v>%.0f</v></c>
    </row>`, row, row, escapeXlsx(chapNum), row, escapeXlsx(chap.Titre), row, chap.TotalChapitreHT))
		row++
	}
	lastChapRow := row - 1

	row++ // vide

	// Totaux
	recapHtRow := row
	if lastChapRow >= firstChapRow {
		sb.WriteString(fmt.Sprintf(`<row r="%d" ht="22" customHeight="1">
      <c r="A%d" s="10"/>
      <c r="B%d" s="10" t="inlineStr"><is><t>TOTAL GENERAL HORS TAXES (HT)</t></is></c>
      <c r="C%d" s="10"><f>SUM(C%d:C%d)</f><v>%.0f</v></c>
    </row>`, row, row, row, row, firstChapRow, lastChapRow, data.TotalHT))
	} else {
		sb.WriteString(fmt.Sprintf(`<row r="%d" ht="22" customHeight="1">
      <c r="A%d" s="10"/>
      <c r="B%d" s="10" t="inlineStr"><is><t>TOTAL GENERAL HORS TAXES (HT)</t></is></c>
      <c r="C%d" s="10"><v>%.0f</v></c>
    </row>`, row, row, row, row, data.TotalHT))
	}
	row++

	recapTvaRow := row
	sb.WriteString(fmt.Sprintf(`<row r="%d" ht="20" customHeight="1">
    <c r="A%d" s="9"/>
    <c r="B%d" s="9" t="inlineStr"><is><t>TVA (%.1f%%)</t></is></c>
    <c r="C%d" s="9"><f>C%d*%.2f</f><v>%.0f</v></c>
  </row>`, row, row, row, data.TauxTVA, row, recapHtRow, data.TauxTVA/100.0, data.TotalTVA))
	row++

	sb.WriteString(fmt.Sprintf(`<row r="%d" ht="24" customHeight="1">
    <c r="A%d" s="10"/>
    <c r="B%d" s="10" t="inlineStr"><is><t>TOTAL GENERAL TOUTES TAXES COMPRISES (TTC)</t></is></c>
    <c r="C%d" s="10"><f>C%d+C%d</f><v>%.0f</v></c>
  </row>`, row, row, row, row, recapHtRow, recapTvaRow, data.TotalTTC))
	row++

	row++ // vide
	ttcLettres := data.TotalTTCLettres
	if ttcLettres == "" && data.TotalTTC > 0 {
		ttcLettres = NombreEnLettres(int64(data.TotalTTC)) + " Francs CFA TTC"
	}
	if ttcLettres != "" {
		sb.WriteString(fmt.Sprintf(`<row r="%d"><c r="A%d" s="2" t="inlineStr"><is><t>Montant arrêté à la somme de : %s</t></is></c></row>`, row, row, escapeXlsx(ttcLettres)))
		row++
	}

	sb.WriteString(`</sheetData></worksheet>`)
	return sb.String()
}

// -------------------------------------------------------------
// Convertisseur de Nombres en Lettres (Français / FCFA)
// -------------------------------------------------------------

var unites = []string{"", "un", "deux", "trois", "quatre", "cinq", "six", "sept", "huit", "neuf"}
var dizaines = []string{"", "dix", "vingt", "trente", "quarante", "cinquante", "soixante", "soixante-dix", "quatre-vingts", "quatre-vingt-dix"}

func NombreEnLettres(n int64) string {
	if n == 0 {
		return "zéro"
	}
	if n < 0 {
		return "moins " + NombreEnLettres(-n)
	}

	var res []string

	milliards := n / 1000000000
	n %= 1000000000
	if milliards > 0 {
		if milliards == 1 {
			res = append(res, "un milliard")
		} else {
			res = append(res, centaineEnLettres(milliards)+" milliards")
		}
	}

	millions := n / 1000000
	n %= 1000000
	if millions > 0 {
		if millions == 1 {
			res = append(res, "un million")
		} else {
			res = append(res, centaineEnLettres(millions)+" millions")
		}
	}

	milliers := n / 1000
	n %= 1000
	if milliers > 0 {
		if milliers == 1 {
			res = append(res, "mille")
		} else {
			res = append(res, centaineEnLettres(milliers)+" mille")
		}
	}

	if n > 0 {
		res = append(res, centaineEnLettres(n))
	}

	return strings.Join(res, " ")
}

func centaineEnLettres(n int64) string {
	var parts []string
	c := n / 100
	reste := n % 100

	if c > 0 {
		if c == 1 {
			parts = append(parts, "cent")
		} else if reste == 0 {
			parts = append(parts, unites[c]+" cents")
		} else {
			parts = append(parts, unites[c]+" cent")
		}
	}

	if reste > 0 {
		if reste < 10 {
			parts = append(parts, unites[reste])
		} else if reste >= 10 && reste <= 19 {
			special := []string{"dix", "onze", "douze", "treize", "quatorze", "quinze", "seize", "dix-sept", "dix-huit", "dix-neuf"}
			parts = append(parts, special[reste-10])
		} else if reste >= 70 && reste <= 79 {
			if reste == 71 {
				parts = append(parts, "soixante et onze")
			} else {
				parts = append(parts, "soixante-"+centaineEnLettres(reste-60))
			}
		} else if reste >= 90 && reste <= 99 {
			parts = append(parts, "quatre-vingt-"+centaineEnLettres(reste-80))
		} else {
			d := reste / 10
			u := reste % 10
			dStr := dizaines[d]
			if u == 1 && d < 8 {
				parts = append(parts, dStr+" et un")
			} else if u > 0 {
				if d == 8 {
					dStr = "quatre-vingt"
				}
				parts = append(parts, dStr+"-"+unites[u])
			} else {
				parts = append(parts, dStr)
			}
		}
	}

	return strings.Join(parts, " ")
}
