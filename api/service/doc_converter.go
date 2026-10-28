package service

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// ConvertDocumentToText converts office documents (xlsx, docx) or plain text to standard text/csv for Gemini.
// If the document is already a PDF or image, it is returned unchanged.
func ConvertDocumentToText(doc Document) (Document, error) {
	lowerName := strings.ToLower(doc.Name)
	lowerMime := strings.ToLower(doc.MimeType)

	// Cas 1 : Excel (.xlsx)
	if strings.HasSuffix(lowerName, ".xlsx") || strings.Contains(lowerMime, "spreadsheetml.sheet") {
		txt, err := extractXlsxToText(doc.Bytes)
		if err == nil && len(strings.TrimSpace(txt)) > 0 {
			return Document{
				Name:     doc.Name + ".txt",
				Bytes:    []byte(txt),
				MimeType: "text/plain",
			}, nil
		}
	}

	// Cas 2 : Word (.docx)
	if strings.HasSuffix(lowerName, ".docx") || strings.Contains(lowerMime, "wordprocessingml.document") {
		txt, err := extractDocxToText(doc.Bytes)
		if err == nil && len(strings.TrimSpace(txt)) > 0 {
			return Document{
				Name:     doc.Name + ".txt",
				Bytes:    []byte(txt),
				MimeType: "text/plain",
			}, nil
		}
	}

	// Cas 3 : Fichiers texte ou CSV
	if strings.HasSuffix(lowerName, ".csv") || strings.Contains(lowerMime, "csv") {
		return Document{
			Name:     doc.Name,
			Bytes:    doc.Bytes,
			MimeType: "text/csv",
		}, nil
	}

	// Fichier standard (PDF, images, etc.) : laisser tel quel
	return doc, nil
}

// extractXlsxToText extrait le contenu de toutes les feuilles d'un classeur Excel en texte tabulé.
func extractXlsxToText(xlsxBytes []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(xlsxBytes), int64(len(xlsxBytes)))
	if err != nil {
		return "", fmt.Errorf("lecture archive xlsx : %w", err)
	}

	// 1. Lire sharedStrings.xml si présent
	var sharedStrings []string
	for _, f := range zr.File {
		if f.Name == "xl/sharedStrings.xml" {
			rc, err := f.Open()
			if err != nil {
				continue
			}
			sharedStrings = parseSharedStrings(rc)
			_ = rc.Close()
			break
		}
	}

	// 2. Parcourir et extraire les feuilles
	var sb strings.Builder
	sheetIdx := 1
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "xl/worksheets/sheet") && strings.HasSuffix(f.Name, ".xml") {
			rc, err := f.Open()
			if err != nil {
				continue
			}
			sheetContent := parseSheet(rc, sharedStrings)
			_ = rc.Close()

			if strings.TrimSpace(sheetContent) != "" {
				sb.WriteString(fmt.Sprintf("--- FEUILLE %d (%s) ---\n", sheetIdx, f.Name))
				sb.WriteString(sheetContent)
				sb.WriteString("\n\n")
				sheetIdx++
			}
		}
	}

	return sb.String(), nil
}

func parseSharedStrings(r io.Reader) []string {
	var sst struct {
		Si []struct {
			T string `xml:"t"`
			R []struct {
				T string `xml:"t"`
			} `xml:"r"`
		} `xml:"si"`
	}

	decoder := xml.NewDecoder(r)
	if err := decoder.Decode(&sst); err != nil {
		return nil
	}

	res := make([]string, len(sst.Si))
	for i, si := range sst.Si {
		if si.T != "" {
			res[i] = si.T
		} else if len(si.R) > 0 {
			var partSb strings.Builder
			for _, rPart := range si.R {
				partSb.WriteString(rPart.T)
			}
			res[i] = partSb.String()
		}
	}
	return res
}

func parseSheet(r io.Reader, sharedStrings []string) string {
	var sheet struct {
		Rows []struct {
			R int `xml:"r,attr"`
			C []struct {
				R  string `xml:"r,attr"`
				T  string `xml:"t,attr"`
				V  string `xml:"v"`
				Is struct {
					T string `xml:"t"`
				} `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}

	decoder := xml.NewDecoder(r)
	if err := decoder.Decode(&sheet); err != nil {
		return ""
	}

	var sb strings.Builder
	for _, row := range sheet.Rows {
		var cellValues []string
		for _, cell := range row.C {
			val := ""
			switch cell.T {
			case "s":
				idx, err := strconv.Atoi(cell.V)
				if err == nil && idx >= 0 && idx < len(sharedStrings) {
					val = sharedStrings[idx]
				}
			case "inlineStr":
				val = cell.Is.T
			default:
				val = cell.V
			}
			val = strings.TrimSpace(strings.ReplaceAll(val, "\n", " "))
			cellValues = append(cellValues, val)
		}

		// N'écrire la ligne que si elle contient au moins une cellule non vide
		hasContent := false
		for _, v := range cellValues {
			if v != "" {
				hasContent = true
				break
			}
		}
		if hasContent {
			sb.WriteString(strings.Join(cellValues, "\t"))
			sb.WriteString("\n")
		}
	}

	return sb.String()
}

// extractDocxToText extrait le texte d'un document Word .docx en préservant les retours et les colonnes de tableau.
func extractDocxToText(docxBytes []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(docxBytes), int64(len(docxBytes)))
	if err != nil {
		return "", fmt.Errorf("lecture archive docx : %w", err)
	}

	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, err := f.Open()
			if err != nil {
				return "", err
			}
			defer rc.Close()

			decoder := xml.NewDecoder(rc)
			var sb strings.Builder

			for {
				tok, err := decoder.Token()
				if err != nil {
					break
				}
				switch elem := tok.(type) {
				case xml.StartElement:
					// Fin de cellule de tableau -> tabulation
					if elem.Name.Local == "tc" {
						// début d'une cellule
					}
				case xml.EndElement:
					if elem.Name.Local == "p" {
						sb.WriteString("\n")
					} else if elem.Name.Local == "tc" {
						sb.WriteString("\t")
					} else if elem.Name.Local == "tr" {
						sb.WriteString("\n")
					}
				case xml.CharData:
					sb.Write(elem)
				}
			}
			return sb.String(), nil
		}
	}

	return "", fmt.Errorf("fichier word/document.xml introuvable")
}
