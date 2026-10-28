package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"agents-dao-platform/model"
	"golang.org/x/oauth2"
)

type FinancialOfferService interface {
	GetFinancialOffer(ctx context.Context, projectID string) (*model.FinancialOfferData, error)
	ExtractFinancialOfferFromDAO(ctx context.Context, token *oauth2.Token, projectID string) (*model.FinancialOfferData, error)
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

func (s *financialOfferService) ExtractFinancialOfferFromDAO(ctx context.Context, token *oauth2.Token, projectID string) (*model.FinancialOfferData, error) {
	project, err := s.repo.GetProject(projectID)
	if err != nil {
		return nil, err
	}

	// Collecter les documents du dossier 01_Dossier_DAO_Brut sur Google Drive
	var targetFolderID string
	for _, f := range project.Folders {
		if strings.Contains(f.Nom, "01_Dossier_DAO_Brut") || strings.Contains(f.Nom, "DAO_Brut") || f.Categorie == "01_DAO_ORIGINAL" {
			targetFolderID = f.GoogleFolderID
			break
		}
	}

	var docsToAnalyze []Document
	if targetFolderID != "" && token != nil {
		driveFiles, _ := s.drive.ListFolderFiles(ctx, token, targetFolderID)
		for _, df := range driveFiles {
			if df.MimeType == "application/vnd.google-apps.folder" {
				continue
			}
			lower := strings.ToLower(df.Name)
			// Prioriser CCTP, DQE, BPU, CPS, Devis
			if strings.Contains(lower, "dqe") || strings.Contains(lower, "bpu") || strings.Contains(lower, "cctp") ||
				strings.Contains(lower, "prix") || strings.Contains(lower, "devis") || strings.Contains(lower, "dao") {
				b, mime, err := s.drive.DownloadFile(ctx, token, df.Id)
				if err == nil && len(b) > 0 {
					docsToAnalyze = append(docsToAnalyze, Document{
						Name:     df.Name,
						Bytes:    b,
						MimeType: mime,
					})
				}
			}
		}
	}

	instruction := fmt.Sprintf(`Analyse en détail les pièces du DAO pour le projet « %s » (Acheteur: %s, N°: %s).
Extrais méticuleusement l'intégralité du Cadre du Bordereau des Prix Unitaires (BPU) et du Devis Quantitatif et Estimatif (DQE) :
- Regroupe par chapitres officiels (ex: Installation de chantier, Terrassements, Corps de chaussée, Pavage, Assainissement, Signalisation, etc.).
- Pour chaque prix : extrais son numéro officiel, sa désignation détaillée, son unité et sa quantité exacte prescrite.
- Si un prix unitaire indicatif est présent dans le DAO, indique-le ; sinon mets 0.
- Respecte le taux de TVA en vigueur au Sénégal (18%%).`, project.Titre, project.Acheteur, project.NumeroDAO)

	outJSON, err := s.agents.ExecuteAgentTask(ctx, FinancialEstimatorAgent, docsToAnalyze, instruction)
	if err != nil {
		return nil, fmt.Errorf("erreur extraction IA du BPU/DQE : %w", err)
	}

	var extracted model.FinancialOfferData
	if err := json.Unmarshal([]byte(outJSON), &extracted); err != nil {
		return nil, fmt.Errorf("décodage du devis extrait impossible : %w", err)
	}

	extracted.ProjectID = project.ID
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
