package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"agents-dao-platform/model"
	"google.golang.org/api/drive/v3"
	"golang.org/x/oauth2"
)

type FinancialOfferService interface {
	GetFinancialOffer(ctx context.Context, projectID string) (*model.FinancialOfferData, error)
	ExtractFinancialOfferFromDAO(ctx context.Context, token *oauth2.Token, projectID string, specificFileID string) (*model.FinancialOfferData, error)
	SaveFinancialOffer(ctx context.Context, projectID string, data *model.FinancialOfferData) error
	GenerateXlsx(ctx context.Context, projectID string) ([]byte, string, error)
	ExportFinancialOfferToDrive(ctx context.Context, token *oauth2.Token, projectID string) (string, string, error)
}

type financialOfferService struct {
	repo   ProjectRepository
	agents AgentService
	drive  DriveService
}

func NewFinancialOfferService(repo ProjectRepository, as AgentService, ds DriveService) FinancialOfferService {
	return &financialOfferService{
		repo:   repo,
		agents: as,
		drive:  ds,
	}
}

func (s *financialOfferService) GetFinancialOffer(ctx context.Context, projectID string) (*model.FinancialOfferData, error) {
	project, err := s.repo.GetProject(projectID)
	if err != nil {
		return nil, err
	}

	// Si déjà sauvegardé
	if strings.TrimSpace(project.OffreFinanciereJSON) != "" {
		var data model.FinancialOfferData
		if err := json.Unmarshal([]byte(project.OffreFinanciereJSON), &data); err == nil && len(data.Chapitres) > 0 {
			s.recalculateTotals(&data)
			return &data, nil
		}
	}

	// Initialisation par défaut
	data := s.createDefaultFinancialOffer(project)
	s.recalculateTotals(data)
	return data, nil
}

// scoreQuotationFile évalue la probabilité qu'un fichier soit un cadre de devis / BPU / DQE officiel
func scoreQuotationFile(filename string) int {
	lower := strings.ToLower(filename)
	score := 0

	// 1. Termes explicites de chiffrage / devis / bordereau (Priorité maximale)
	if strings.Contains(lower, "dqe") || strings.Contains(lower, "bpu") ||
		strings.Contains(lower, "devis") || strings.Contains(lower, "bordereau") ||
		strings.Contains(lower, "quantitatif") || strings.Contains(lower, "estimatif") ||
		strings.Contains(lower, "chiffrage") || strings.Contains(lower, "cadre_devis") ||
		strings.Contains(lower, "cadre devis") || strings.Contains(lower, "cadre_dqe") ||
		strings.Contains(lower, "cadre dqe") || strings.Contains(lower, "cadre_bpu") ||
		strings.Contains(lower, "cadre bpu") || strings.Contains(lower, "sous-detail") ||
		strings.Contains(lower, "sous detail") {
		score += 120
	}

	// 2. Extensions généralement dédiées aux devis / tableaux Excel
	if strings.HasSuffix(lower, ".xlsx") || strings.HasSuffix(lower, ".xls") {
		score += 60
	}

	// 3. Termes secondaires associés aux prix et spécifications techniques
	if strings.Contains(lower, "prix") {
		score += 35
	}
	if strings.Contains(lower, "cadre") {
		score += 30
	}
	if strings.Contains(lower, "cctp") || strings.Contains(lower, "cps") || strings.Contains(lower, "technique") {
		score += 15
	}

	// 4. Termes généraux de DAO (Dossier global complet)
	if strings.Contains(lower, "dao") || strings.Contains(lower, "dpao") || strings.Contains(lower, "rpao") {
		score += 5
	}

	return score
}

type fileCandidate struct {
	file  *drive.File
	score int
}

func (s *financialOfferService) ExtractFinancialOfferFromDAO(ctx context.Context, token *oauth2.Token, projectID string, specificFileID string) (*model.FinancialOfferData, error) {
	project, err := s.repo.GetProject(projectID)
	if err != nil {
		return nil, err
	}

	var docsToAnalyze []Document
	var sourceDocNames []string

	// Branche 1 : L'utilisateur a explicitement ciblé un fichier spécifique (ou devis identifié)
	if specificFileID != "" && token != nil {
		fMeta, err := s.drive.GetFile(ctx, token, specificFileID)
		var fileName string
		if err == nil && fMeta != nil {
			fileName = fMeta.Name
		} else {
			fileName = "Fichier_Devis_Cible"
		}

		b, mime, err := s.drive.DownloadFile(ctx, token, specificFileID)
		if err != nil || len(b) == 0 {
			return nil, fmt.Errorf("impossible de télécharger le fichier cible sélectionné (%s) : %v", fileName, err)
		}

		convertedDoc, _ := ConvertDocumentToText(Document{
			Name:     fileName,
			Bytes:    b,
			MimeType: mime,
		})
		docsToAnalyze = append(docsToAnalyze, convertedDoc)
		sourceDocNames = append(sourceDocNames, fileName)
	} else if token != nil {
		// Branche 2 : Détection intelligente prioritaire dans le dossier 01_Dossier_DAO_Brut
		var targetFolderID string
		for _, f := range project.Folders {
			if strings.Contains(f.Nom, "01_Dossier_DAO_Brut") || strings.Contains(f.Nom, "DAO_Brut") || f.Categorie == "01_DAO_ORIGINAL" {
				targetFolderID = f.GoogleFolderID
				break
			}
		}

		if targetFolderID != "" {
			driveFiles, _ := s.drive.ListFolderFiles(ctx, token, targetFolderID)
			var candidates []fileCandidate

			for _, df := range driveFiles {
				if df.MimeType == "application/vnd.google-apps.folder" {
					continue
				}
				score := scoreQuotationFile(df.Name)
				if score > 0 {
					candidates = append(candidates, fileCandidate{file: df, score: score})
				}
			}

			// Trier les candidats par pertinence décroissante
			sort.Slice(candidates, func(i, j int) bool {
				return candidates[i].score > candidates[j].score
			})

			// Vérifier si des pièces de devis dédiées existent (score >= 100)
			hasDedicatedQuotation := len(candidates) > 0 && candidates[0].score >= 100

			var selectedFiles []*drive.File
			if hasDedicatedQuotation {
				// Prendre uniquement les fichiers de devis / BPU / DQE dédiés (jusqu'à 2 fichiers ex: BPU + DQE)
				for _, c := range candidates {
					if c.score >= 100 && len(selectedFiles) < 2 {
						selectedFiles = append(selectedFiles, c.file)
					}
				}
			} else if len(candidates) > 0 {
				// Sinon, se rabattre sur le document DAO principal
				selectedFiles = append(selectedFiles, candidates[0].file)
			}

			// Télécharger et convertir les fichiers sélectionnés
			for _, sf := range selectedFiles {
				b, mime, err := s.drive.DownloadFile(ctx, token, sf.Id)
				if err == nil && len(b) > 0 {
					convertedDoc, _ := ConvertDocumentToText(Document{
						Name:     sf.Name,
						Bytes:    b,
						MimeType: mime,
					})
					docsToAnalyze = append(docsToAnalyze, convertedDoc)
					sourceDocNames = append(sourceDocNames, sf.Name)
				}
			}
		}
	}

	if len(docsToAnalyze) == 0 {
		return nil, fmt.Errorf("aucun document de chiffrage ou DAO trouvé dans le dossier original de consultation")
	}

	sourceDocLabel := strings.Join(sourceDocNames, ", ")

	instruction := fmt.Sprintf(`Tu es l'Expert en Chiffrage Financier et Analyse de DAO.
Analyse en détail les pièces fournies (notamment la pièce de chiffrage « %s ») pour le projet « %s » (Acheteur: %s, N°: %s).
Extrais méticuleusement l'intégralité du Cadre du Bordereau des Prix Unitaires (BPU) et du Devis Quantitatif et Estimatif (DQE) :
- Regroupe par chapitres officiels (ex: Installation de chantier, Terrassements, Corps de chaussée, Pavage, Assainissement, Signalisation, etc.).
- Pour chaque prix : extrais son numéro officiel (ex: 101, 1.1), sa désignation détaillée, son unité (m2, m3, ml, u, fft, etc.) et sa quantité exacte prescrite.
- Si un prix unitaire indicatif ou prescrit est présent dans le devis, indique-le ; sinon mets 0.
- Respecte le taux de TVA en vigueur au Sénégal (18%%).`, sourceDocLabel, project.Titre, project.Acheteur, project.NumeroDAO)

	outJSON, err := s.agents.ExecuteAgentTask(ctx, FinancialEstimatorAgent, docsToAnalyze, instruction)
	if err != nil {
		return nil, fmt.Errorf("erreur extraction IA du BPU/DQE : %w", err)
	}

	var extracted model.FinancialOfferData
	if err := json.Unmarshal([]byte(outJSON), &extracted); err != nil {
		return nil, fmt.Errorf("décodage du devis extrait impossible : %w", err)
	}

	extracted.ProjectID = project.ID
	extracted.SourceDocument = sourceDocLabel
	if extracted.Titre == "" {
		extracted.Titre = fmt.Sprintf("BPU & DQE - %s", project.Titre)
	}
	if extracted.Devise == "" {
		extracted.Devise = "FCFA"
	}
	if extracted.TauxTVA <= 0 {
		extracted.TauxTVA = 18.0
	}

	s.recalculateTotals(&extracted)

	// Sauvegarde automatique
	_ = s.SaveFinancialOffer(ctx, projectID, &extracted)

	return &extracted, nil
}

func (s *financialOfferService) SaveFinancialOffer(ctx context.Context, projectID string, data *model.FinancialOfferData) error {
	project, err := s.repo.GetProject(projectID)
	if err != nil {
		return err
	}

	s.recalculateTotals(data)

	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}

	project.OffreFinanciereJSON = string(raw)
	project.UpdatedAt = time.Now()
	project.Tasks, project.Folders = nil, nil
	_, err = s.repo.UpdateProject(project)
	return err
}

func (s *financialOfferService) GenerateXlsx(ctx context.Context, projectID string) ([]byte, string, error) {
	data, err := s.GetFinancialOffer(ctx, projectID)
	if err != nil {
		return nil, "", err
	}

	project, err := s.repo.GetProject(projectID)
	if err != nil {
		return nil, "", err
	}

	company, _ := s.repo.GetCompanyProfile()

	generator := NewXlsxGenerator()
	xlsxBytes, err := generator.GenerateFinancialExcel(project, company, data)
	if err != nil {
		return nil, "", fmt.Errorf("erreur génération classeur excel: %w", err)
	}

	cleanTitle := sanitizeFileName(project.Titre)
	if cleanTitle == "" {
		cleanTitle = project.ID
	}
	fileName := fmt.Sprintf("Offre_Financiere_BPU_DQE_%s.xlsx", cleanTitle)

	return xlsxBytes, fileName, nil
}

func (s *financialOfferService) ExportFinancialOfferToDrive(ctx context.Context, token *oauth2.Token, projectID string) (string, string, error) {
	data, err := s.GetFinancialOffer(ctx, projectID)
	if err != nil {
		return "", "", err
	}

	project, err := s.repo.GetProject(projectID)
	if err != nil {
		return "", "", err
	}

	// Rechercher le dossier 04_Offre_Financiere du projet
	targetFolderID := ""
	for _, f := range project.Folders {
		if strings.Contains(f.Nom, "04_Offre_Financiere") || f.Categorie == "04_Offre_Financiere" || f.Categorie == "04_FINANCIER" {
			targetFolderID = f.GoogleFolderID
			break
		}
	}

	// Si absent, créer sous la racine du projet
	if targetFolderID == "" && project.DriveFolderID != "" {
		created, fErr := s.drive.CreateFolder(ctx, token, "04_Offre_Financiere", project.DriveFolderID)
		if fErr == nil {
			targetFolderID = created.Id
		}
	}

	if targetFolderID == "" {
		return "", "", fmt.Errorf("dossier 04_Offre_Financiere introuvable sur Google Drive")
	}

	// Générer le classeur Excel
	xlsxBytes, fileName, err := s.GenerateXlsx(ctx, projectID)
	if err != nil {
		return "", "", err
	}

	// Téléverser sur Google Drive
	uploaded, upErr := s.drive.UploadFile(ctx, token, targetFolderID, fileName, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", bytes.NewReader(xlsxBytes))
	if upErr != nil {
		return "", "", fmt.Errorf("erreur téléversement classeur excel sur Drive: %w", upErr)
	}

	now := time.Now()
	data.DriveFileID = uploaded.Id
	data.DriveFileURL = uploaded.WebViewLink
	data.LastExportedAt = &now
	_ = s.SaveFinancialOffer(ctx, projectID, data)

	// Mettre à jour la tâche de chiffrage financier du projet si présente
	for _, t := range project.Tasks {
		lower := strings.ToLower(t.Titre)
		if strings.Contains(lower, "financier") || strings.Contains(lower, "bpu") || strings.Contains(lower, "dqe") || strings.Contains(lower, "chiffrer") {
			_ = s.repo.UpdateTaskStatus(t.ID, model.TaskTerminee)
		}
	}

	return uploaded.Id, uploaded.WebViewLink, nil
}

// recalculateTotals recalcule les montants HT par ligne, par chapitre, TVA et TTC
func (s *financialOfferService) recalculateTotals(data *model.FinancialOfferData) {
	if data == nil {
		return
	}
	if data.TauxTVA <= 0 {
		data.TauxTVA = 18.0
	}
	if data.Devise == "" {
		data.Devise = "FCFA"
	}

	totalHT := 0.0

	for cIdx := range data.Chapitres {
		chap := &data.Chapitres[cIdx]
		chapTotal := 0.0
		for iIdx := range chap.Items {
			item := &chap.Items[iIdx]
			item.PrixTotalHT = item.Quantite * item.PrixUnitaire
			if item.PrixUnitaire > 0 && item.PrixLettres == "" {
				item.PrixLettres = NombreEnLettres(int64(item.PrixUnitaire)) + " " + data.Devise
			}
			chapTotal += item.PrixTotalHT
		}
		chap.TotalChapitreHT = chapTotal
		totalHT += chapTotal
	}

	data.TotalHT = totalHT
	data.TotalTVA = totalHT * (data.TauxTVA / 100.0)
	data.TotalTTC = data.TotalHT + data.TotalTVA

	if data.TotalTTC > 0 {
		data.TotalTTCLettres = NombreEnLettres(int64(data.TotalTTC)) + " " + data.Devise + " TTC"
	}
}

// createDefaultFinancialOffer initialise un cadre de devis BTP standard si le projet n'en a pas encore
func (s *financialOfferService) createDefaultFinancialOffer(project *model.Project) *model.FinancialOfferData {
	return &model.FinancialOfferData{
		ProjectID: project.ID,
		Titre:     fmt.Sprintf("Offre Financière (BPU & DQE) - %s", project.Titre),
		Devise:    "FCFA",
		TauxTVA:   18.0,
		Chapitres: []model.FinancialChapter{
			{
				Numero: "CHAPITRE 1",
				Titre:  "INSTALLATION ET REPLI DU CHANTIER",
				Items: []model.FinancialItem{
					{NumeroPrix: "101", Designation: "Amenée, installation générale du chantier, panneaux de signalisation et repli", Unite: "fft", Quantite: 1.0, PrixUnitaire: 0},
					{NumeroPrix: "102", Designation: "Fourniture de bureau de chantier et équipements pour le contrôle", Unite: "mois", Quantite: 6.0, PrixUnitaire: 0},
				},
			},
			{
				Numero: "CHAPITRE 2",
				Titre:  "TERRASSEMENTS ET DEBLAIS",
				Items: []model.FinancialItem{
					{NumeroPrix: "201", Designation: "Décapage de la terre végétale sur 20 cm d'épaisseur", Unite: "m2", Quantite: 4500.0, PrixUnitaire: 0},
					{NumeroPrix: "202", Designation: "Déblais mis en dépôt ou évacués à la décharge publique agréée", Unite: "m3", Quantite: 1200.0, PrixUnitaire: 0},
					{NumeroPrix: "203", Designation: "Purge et remblais en matériaux d'apport sélectionnés (Graveleux latéritique)", Unite: "m3", Quantite: 950.0, PrixUnitaire: 0},
				},
			},
			{
				Numero: "CHAPITRE 3",
				Titre:  "CORPS DE CHAUSSEE ET REVETEMENT EN PAVES",
				Items: []model.FinancialItem{
					{NumeroPrix: "301", Designation: "Couche de fondation en graveleux latéritique naturel compacté à 95% OPM", Unite: "m3", Quantite: 1350.0, PrixUnitaire: 0},
					{NumeroPrix: "302", Designation: "Couche de base en graveleux latéritique traité au ciment (3%)", Unite: "m3", Quantite: 900.0, PrixUnitaire: 0},
					{NumeroPrix: "303", Designation: "Lit de pose en sable propre de concassage (épaisseur 4 à 5 cm)", Unite: "m2", Quantite: 6000.0, PrixUnitaire: 0},
					{NumeroPrix: "304", Designation: "Fourniture et pose de pavés autobloquants en béton haute résistance (épaisseur 8 cm)", Unite: "m2", Quantite: 6000.0, PrixUnitaire: 0},
					{NumeroPrix: "305", Designation: "Fourniture et pose de bordures de trottoir type T2 y compris lit de béton", Unite: "ml", Quantite: 1200.0, PrixUnitaire: 0},
				},
			},
			{
				Numero: "CHAPITRE 4",
				Titre:  "ASSAINISSEMENT PLUVIAL ET DRAINAGE",
				Items: []model.FinancialItem{
					{NumeroPrix: "401", Designation: "Caniveaux préfabriqués en béton armé sous trottoirs (section 60x60 cm)", Unite: "ml", Quantite: 450.0, PrixUnitaire: 0},
					{NumeroPrix: "402", Designation: "Dallettes de couverture amovibles en béton armé pour caniveaux", Unite: "ml", Quantite: 450.0, PrixUnitaire: 0},
					{NumeroPrix: "403", Designation: "Regards de visite et avaloirs avec grilles à fentes", Unite: "u", Quantite: 18.0, PrixUnitaire: 0},
				},
			},
		},
	}
}
