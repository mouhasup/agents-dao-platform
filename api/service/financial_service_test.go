package service

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestScoreQuotationFile(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		minScore int
		isDevis  bool
	}{
		{"DQE Excel", "Cadre_DQE_Estimatif.xlsx", 180, true},
		{"BPU PDF", "Bordereau_Des_Prix_Unitaires.pdf", 120, true},
		{"Cadre devis", "cadre_devis_travaux.docx", 120, true},
		{"Devis estimatif simple", "devis_estimatif.pdf", 120, true},
		{"Chiffrage projet", "chiffrage_lot1.xlsx", 180, true},
		{"CCTP Technique", "CCTP_Voirie.pdf", 15, false},
		{"DAO Complet general", "DAO_Pavage_Matam.pdf", 5, false},
		{"Reglement", "Reglement_Consultation.pdf", 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			score := scoreQuotationFile(tt.filename)
			if score < tt.minScore {
				t.Errorf("scoreQuotationFile(%s) = %d, expected >= %d", tt.filename, score, tt.minScore)
			}
			isDevis := score >= 100
			if isDevis != tt.isDevis {
				t.Errorf("scoreQuotationFile(%s) isDevis = %v, expected %v", tt.filename, isDevis, tt.isDevis)
			}
		})
	}
}

func TestConvertXlsxToText(t *testing.T) {
	// Créer un petit fichier .xlsx valide en mémoire
	buf := new(bytes.Buffer)
	zw := zip.NewWriter(buf)

	// sharedStrings.xml
	sstXml := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <si><t>N° Prix</t></si>
  <si><t>Désignation</t></si>
  <si><t>Fourniture et pose de pavés</t></si>
</sst>`
	fSst, err := zw.Create("xl/sharedStrings.xml")
	if err != nil {
		t.Fatalf("Create sharedStrings: %v", err)
	}
	fSst.Write([]byte(sstXml))

	// sheet1.xml
	sheetXml := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="s"><v>0</v></c>
      <c r="B1" t="s"><v>1</v></c>
    </row>
    <row r="2">
      <c r="A2"><v>101</v></c>
      <c r="B2" t="s"><v>2</v></c>
    </row>
  </sheetData>
</worksheet>`
	fSheet, err := zw.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatalf("Create sheet1: %v", err)
	}
	fSheet.Write([]byte(sheetXml))
	zw.Close()

	doc := Document{
		Name:     "cadre_dqe.xlsx",
		Bytes:    buf.Bytes(),
		MimeType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	}

	converted, err := ConvertDocumentToText(doc)
	if err != nil {
		t.Fatalf("ConvertDocumentToText: %v", err)
	}

	text := string(converted.Bytes)
	if !strings.Contains(text, "Fourniture et pose de pavés") {
		t.Errorf("Texte extrait ne contient pas 'Fourniture et pose de pavés' : %s", text)
	}
	if !strings.Contains(text, "101") {
		t.Errorf("Texte extrait ne contient pas '101' : %s", text)
	}
	if converted.MimeType != "text/plain" {
		t.Errorf("MimeType attendu text/plain, reçu %s", converted.MimeType)
	}
}
