'use client';

import { useState, useTransition } from "react";
import {
  FinancialOfferData,
  FinancialChapter,
  FinancialItem,
  DriveDocument,
} from "./types";
import {
  Coins,
  Sparkles,
  RefreshCw,
  CheckCircle2,
  FolderCheck,
  ExternalLink,
  Save,
  Download,
  AlertCircle,
  FileSpreadsheet,
  Plus,
  Trash2,
  ChevronDown,
  ChevronRight,
  Calculator,
  Percent,
  FileText,
  FileCheck,
  FileSearch,
} from "lucide-react";

interface FinancialOfferEditorProps {
  projectId: string;
  data: FinancialOfferData;
  docs?: DriveDocument[];
  onRefresh: () => Promise<void>;
}

export default function FinancialOfferEditor({
  projectId,
  data: initialData,
  docs = [],
  onRefresh,
}: FinancialOfferEditorProps) {
  const [data, setData] = useState<FinancialOfferData>(initialData);
  const [viewMode, setViewMode] = useState<"DQE" | "BPU">("DQE");
  const [selectedFileId, setSelectedFileId] = useState<string>("auto");
  const [saving, setSaving] = useState(false);
  const [extracting, setExtracting] = useState(false);
  const [exportingDrive, setExportingDrive] = useState(false);
  const [statusMsg, setStatusMsg] = useState<{ text: string; error?: boolean; driveUrl?: string } | null>(null);
  const [collapsedChapters, setCollapsedChapters] = useState<Record<string, boolean>>({});

  const apiUrl = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8080";

  // Recalcul en direct des sous-totaux et totaux
  const recalculate = (updatedData: FinancialOfferData): FinancialOfferData => {
    let totalHT = 0;
    const chapitres = updatedData.chapitres.map((chap) => {
      let chapTotal = 0;
      const items = chap.items.map((it) => {
        const itemTotal = (it.quantite || 0) * (it.prix_unitaire || 0);
        chapTotal += itemTotal;
        return { ...it, prix_total_ht: itemTotal };
      });
      totalHT += chapTotal;
      return { ...chap, items, total_chapitre_ht: chapTotal };
    });

    const tauxTVA = updatedData.taux_tva > 0 ? updatedData.taux_tva : 18.0;
    const totalTVA = totalHT * (tauxTVA / 100);
    const totalTTC = totalHT + totalTVA;

    return {
      ...updatedData,
      chapitres,
      total_ht: totalHT,
      total_tva: totalTVA,
      total_ttc: totalTTC,
    };
  };

  const handlePriceChange = (chapIdx: number, itemIdx: number, val: number) => {
    const chapitres = [...data.chapitres];
    const chap = { ...chapitres[chapIdx] };
    const items = [...chap.items];
    items[itemIdx] = { ...items[itemIdx], prix_unitaire: val };
    chap.items = items;
    chapitres[chapIdx] = chap;

    const recalculated = recalculate({ ...data, chapitres });
    setData(recalculated);
  };

  const handleQuantityChange = (chapIdx: number, itemIdx: number, val: number) => {
    const chapitres = [...data.chapitres];
    const chap = { ...chapitres[chapIdx] };
    const items = [...chap.items];
    items[itemIdx] = { ...items[itemIdx], quantite: val };
    chap.items = items;
    chapitres[chapIdx] = chap;

    const recalculated = recalculate({ ...data, chapitres });
    setData(recalculated);
  };

  const handleDesignationChange = (chapIdx: number, itemIdx: number, val: string) => {
    const chapitres = [...data.chapitres];
    const chap = { ...chapitres[chapIdx] };
    const items = [...chap.items];
    items[itemIdx] = { ...items[itemIdx], designation: val };
    chap.items = items;
    chapitres[chapIdx] = chap;
    setData({ ...data, chapitres });
  };

  const handleAddItem = (chapIdx: number) => {
    const chapitres = [...data.chapitres];
    const chap = { ...chapitres[chapIdx] };
    const newNum = `${chapIdx + 1}.${chap.items.length + 1}`;
    chap.items = [
      ...chap.items,
      {
        numero_prix: newNum,
        designation: "Nouvelle prestation ou fourniture",
        unite: "u",
        quantite: 1,
        prix_unitaire: 0,
        prix_total_ht: 0,
      },
    ];
    chapitres[chapIdx] = chap;
    setData(recalculate({ ...data, chapitres }));
  };

  const handleDeleteItem = (chapIdx: number, itemIdx: number) => {
    const chapitres = [...data.chapitres];
    const chap = { ...chapitres[chapIdx] };
    chap.items = chap.items.filter((_, i) => i !== itemIdx);
    chapitres[chapIdx] = chap;
    setData(recalculate({ ...data, chapitres }));
  };

  const toggleChapter = (chapId: string) => {
    setCollapsedChapters((prev) => ({ ...prev, [chapId]: !prev[chapId] }));
  };

  const isQuotationDoc = (name: string) => {
    const l = name.toLowerCase();
    return (
      l.includes("dqe") ||
      l.includes("bpu") ||
      l.includes("devis") ||
      l.includes("bordereau") ||
      l.includes("quantitatif") ||
      l.includes("estimatif") ||
      l.includes("cadre") ||
      l.includes("chiffrage") ||
      l.includes("prix") ||
      l.endsWith(".xlsx") ||
      l.endsWith(".xls")
    );
  };

  const quotationDocs = (docs || []).filter((d) => isQuotationDoc(d.name));

  // 1. Extraction IA depuis les pièces du DAO
  const handleExtractFromDAO = async () => {
    let targetDesc = "parcours automatique du dossier consultation";
    if (selectedFileId !== "auto") {
      const f = docs?.find((d) => d.id === selectedFileId);
      if (f) targetDesc = `le fichier spécifique « ${f.name} »`;
    } else if (quotationDocs.length > 0) {
      targetDesc = `le devis dédié identifié « ${quotationDocs[0].name} »`;
    }

    if (!confirm(`L'IA va extraire le cadre officiel du BPU/DQE depuis ${targetDesc}. Continuer ?`)) {
      return;
    }
    setExtracting(true);
    setStatusMsg(null);
    try {
      const res = await fetch(`${apiUrl}/api/projects/${projectId}/financial-offer/extract`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        credentials: "include",
        body: JSON.stringify({
          drive_file_id: selectedFileId === "auto" ? "" : selectedFileId,
        }),
      });
      const result = await res.json();
      if (res.ok) {
        setStatusMsg({ text: result.message || "BPU/DQE extrait avec succès !" });
        if (result.data) {
          setData(result.data);
        }
        await onRefresh();
      } else {
        setStatusMsg({ text: result.error || "Erreur lors de l'extraction du devis.", error: true });
      }
    } catch {
      setStatusMsg({ text: "Erreur de communication avec le serveur.", error: true });
    } finally {
      setExtracting(false);
    }
  };

  // 2. Sauvegarder les modifications
  const handleSave = async () => {
    setSaving(true);
    setStatusMsg(null);
    try {
      const res = await fetch(`${apiUrl}/api/projects/${projectId}/financial-offer/save`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        credentials: "include",
        body: JSON.stringify(data),
      });
      const result = await res.json();
      if (res.ok) {
        setStatusMsg({ text: "Offre financière et devis sauvegardés avec succès !" });
        await onRefresh();
      } else {
        setStatusMsg({ text: result.error || "Erreur de sauvegarde.", error: true });
      }
    } catch {
      setStatusMsg({ text: "Erreur de connexion à l'API.", error: true });
    } finally {
      setSaving(false);
    }
  };

  // 3. Téléverser sur Google Drive
  const handleExportDrive = async () => {
    setExportingDrive(true);
    setStatusMsg(null);
    try {
      const res = await fetch(`${apiUrl}/api/projects/${projectId}/financial-offer/export-drive`, {
        method: "POST",
        credentials: "include",
      });
      const result = await res.json();
      if (res.ok) {
        setStatusMsg({
          text: result.message,
          driveUrl: result.file_url,
        });
        await onRefresh();
      } else {
        setStatusMsg({ text: result.error || "Erreur lors de l'export Drive.", error: true });
      }
    } catch {
      setStatusMsg({ text: "Erreur de communication avec l'API.", error: true });
    } finally {
      setExportingDrive(false);
    }
  };

  const formatCurrency = (val?: number) => {
    if (!val && val !== 0) return "0 FCFA";
    return new Intl.NumberFormat("fr-FR").format(Math.round(val)) + ` ${data.devise || "FCFA"}`;
  };

  return (
    <div className="space-y-6 animate-in fade-in duration-200">
      {/* Synthèse Financière Haut de Page */}
      <div className="bg-gradient-to-r from-slate-900 via-indigo-950 to-slate-900 text-white rounded-2xl p-6 shadow-xl border border-slate-800">
        <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-6">
          <div>
            <div className="flex items-center gap-2 flex-wrap">
              <span className="px-2.5 py-0.5 rounded-full text-[11px] font-bold bg-amber-400/20 text-amber-300 border border-amber-400/30 flex items-center gap-1">
                <Coins size={12} />
                Offre Financière & Chiffrage
              </span>
              <span className="text-xs text-slate-400">Devise : {data.devise || "FCFA"}</span>
              {data.source_document && (
                <span
                  className="px-2.5 py-0.5 rounded-full text-[11px] font-medium bg-emerald-500/20 text-emerald-300 border border-emerald-500/30 flex items-center gap-1 max-w-[320px] truncate"
                  title={`Source d'extraction : ${data.source_document}`}
                >
                  <FileCheck size={11} className="shrink-0 text-emerald-400" />
                  <span className="truncate">Source : {data.source_document}</span>
                </span>
              )}
            </div>
            <h2 className="text-xl font-black mt-1 tracking-tight text-white flex items-center gap-2">
              <Calculator className="text-indigo-400" size={22} />
              {data.titre || "Cadre du Bordereau des Prix (BPU) & Devis Estimatif (DQE)"}
            </h2>
            <p className="text-xs text-slate-300 mt-1 max-w-2xl leading-relaxed">
              Saisissez ou ajustez vos prix unitaires. Le classeur Excel généré intègre les vraies formules de calcul pour votre soumission officielle.
            </p>
          </div>

          {/* Cartes Totaux */}
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 shrink-0">
            <div className="bg-white/5 border border-white/10 rounded-xl p-3 min-w-[140px]">
              <span className="text-[10px] font-semibold text-slate-400 uppercase tracking-wider block">Total HT</span>
              <span className="text-base font-black text-slate-100 mt-0.5 block truncate">
                {formatCurrency(data.total_ht)}
              </span>
            </div>
            <div className="bg-white/5 border border-white/10 rounded-xl p-3 min-w-[140px]">
              <span className="text-[10px] font-semibold text-slate-400 uppercase tracking-wider block flex items-center gap-1">
                <Percent size={10} /> TVA ({data.taux_tva || 18}%)
              </span>
              <span className="text-base font-black text-slate-100 mt-0.5 block truncate">
                {formatCurrency(data.total_tva)}
              </span>
            </div>
            <div className="bg-gradient-to-br from-indigo-500/20 to-purple-500/20 border border-indigo-400/30 rounded-xl p-3 min-w-[160px]">
              <span className="text-[10px] font-bold text-indigo-300 uppercase tracking-wider block">Total Général TTC</span>
              <span className="text-lg font-black text-amber-300 mt-0.5 block truncate">
                {formatCurrency(data.total_ttc)}
              </span>
            </div>
          </div>
        </div>

        {/* Total en toutes lettres */}
        {data.total_ttc_lettres && (
          <div className="mt-4 pt-3 border-t border-white/10 text-xs text-slate-300 flex items-center gap-2">
            <span className="font-semibold text-slate-400">Montant arrêté à :</span>
            <span className="font-medium text-amber-200 italic">{data.total_ttc_lettres}</span>
          </div>
        )}
      </div>

      {/* Alerte détection de devis spécifique */}
      {quotationDocs.length > 0 && (
        <div className="bg-gradient-to-r from-amber-50 to-indigo-50 border border-amber-200/90 rounded-2xl p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3 text-xs shadow-xs animate-in fade-in">
          <div className="flex items-center gap-2.5 text-slate-800">
            <span className="w-7 h-7 rounded-lg bg-amber-100 border border-amber-200 text-amber-700 flex items-center justify-center shrink-0">
              <Sparkles size={14} />
            </span>
            <div>
              <p className="font-bold text-slate-900">
                Fichier de devis / bordereau dédié identifié dans le dossier original
              </p>
              <p className="text-slate-600 text-[11px]">
                « <span className="font-semibold text-slate-900">{quotationDocs.map((d) => d.name).join(", ")}</span> » est détecté et priorisé pour un chiffrage précis et sans bruit.
              </p>
            </div>
          </div>
          <span className="text-[11px] font-semibold text-indigo-700 bg-white/90 border border-indigo-200 px-2.5 py-1 rounded-xl shrink-0 self-start sm:self-auto flex items-center gap-1">
            Prise en compte prioritaire active ⭐
          </span>
        </div>
      )}

      {/* Barre d'Actions Principale */}
      <div className="bg-white border border-slate-200 rounded-2xl p-4 shadow-sm flex flex-col lg:flex-row lg:items-center justify-between gap-3">
        {/* Toggle Vue DQE vs BPU */}
        <div className="flex items-center gap-1.5 p-1 bg-slate-100 rounded-xl border border-slate-200 self-start lg:self-auto">
          <button
            type="button"
            onClick={() => setViewMode("DQE")}
            className={`px-3 py-1.5 rounded-lg text-xs font-bold transition-all cursor-pointer ${
              viewMode === "DQE" ? "bg-white text-indigo-700 shadow-xs" : "text-slate-600 hover:text-slate-900"
            }`}
          >
            DQE (Devis Estimatif)
          </button>
          <button
            type="button"
            onClick={() => setViewMode("BPU")}
            className={`px-3 py-1.5 rounded-lg text-xs font-bold transition-all cursor-pointer ${
              viewMode === "BPU" ? "bg-white text-indigo-700 shadow-xs" : "text-slate-600 hover:text-slate-900"
            }`}
          >
            BPU (Bordereau Prix Unitaires)
          </button>
        </div>

        {/* Boutons d'Action & Sélecteur de Source */}
        <div className="flex flex-wrap items-center gap-2">
          {/* Sélecteur de document source si pièces disponibles */}
          {docs && docs.length > 0 && (
            <div className="flex items-center gap-1.5 bg-slate-50 border border-slate-200 rounded-xl px-2.5 py-1.5 text-xs text-slate-700">
              <FileSearch size={13} className="text-slate-500 shrink-0" />
              <select
                value={selectedFileId}
                onChange={(e) => setSelectedFileId(e.target.value)}
                disabled={extracting || saving || exportingDrive}
                className="bg-transparent text-slate-800 font-medium focus:outline-none cursor-pointer max-w-[210px] truncate"
                title="Sélectionnez le document du dossier original à utiliser pour l'extraction"
              >
                <option value="auto">✨ Détection auto (recommandé)</option>
                {docs.map((d) => {
                  const isDev = isQuotationDoc(d.name);
                  return (
                    <option key={d.id} value={d.id}>
                      {isDev ? "⭐ " : "📄 "} {d.name} {isDev ? "(Devis)" : ""}
                    </option>
                  );
                })}
              </select>
            </div>
          )}

          <button
            type="button"
            onClick={handleExtractFromDAO}
            disabled={extracting || saving || exportingDrive}
            title="L'IA analyse le fichier de devis ou le DAO pour extraire automatiquement les chapitres, numéros de prix, libellés et quantités"
            className="inline-flex items-center gap-1.5 px-3.5 py-2 bg-gradient-to-r from-purple-600 to-indigo-600 hover:from-purple-500 hover:to-indigo-500 text-white text-xs font-bold rounded-xl transition-all shadow-sm cursor-pointer disabled:opacity-50"
          >
            <Sparkles size={13} className={extracting ? "animate-spin text-amber-300" : "text-amber-300"} />
            <span>{extracting ? "Extraction IA en cours..." : "Extraire du DAO par l'IA"}</span>
          </button>

          <button
            type="button"
            onClick={handleSave}
            disabled={saving || extracting}
            className="inline-flex items-center gap-1.5 px-3.5 py-2 bg-slate-900 hover:bg-slate-800 text-white text-xs font-semibold rounded-xl transition-all shadow-sm cursor-pointer disabled:opacity-50"
          >
            <Save size={13} />
            <span>{saving ? "Enregistrement..." : "Enregistrer"}</span>
          </button>

          <a
            href={`${apiUrl}/api/projects/${projectId}/financial-offer/download-excel`}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1.5 px-3.5 py-2 bg-emerald-600 hover:bg-emerald-700 text-white text-xs font-bold rounded-xl transition-all shadow-sm cursor-pointer"
            title="Télécharger le classeur Excel (.xlsx) complet avec formules DQE, BPU et Récapitulatif"
          >
            <FileSpreadsheet size={14} />
            <span>Télécharger Excel (.xlsx)</span>
            <Download size={12} />
          </a>

          <button
            type="button"
            onClick={handleExportDrive}
            disabled={exportingDrive || saving || extracting}
            className="inline-flex items-center gap-1.5 px-3.5 py-2 bg-indigo-50 hover:bg-indigo-100 text-indigo-700 border border-indigo-200 text-xs font-bold rounded-xl transition-all cursor-pointer disabled:opacity-50"
            title="Exporter automatiquement le fichier Excel dans 04_Offre_Financiere sur votre Google Drive"
          >
            <FolderCheck size={14} className={exportingDrive ? "animate-spin text-indigo-600" : "text-indigo-600"} />
            <span>{exportingDrive ? "Exportation..." : "Exporter sur Drive"}</span>
          </button>
        </div>
      </div>

      {/* Message de notification / statut */}
      {statusMsg && (
        <div
          className={`p-3.5 rounded-xl text-xs flex items-center justify-between gap-3 animate-in fade-in duration-200 ${
            statusMsg.error
              ? "bg-red-50 text-red-700 border border-red-200"
              : "bg-emerald-50 text-emerald-800 border border-emerald-200"
          }`}
        >
          <div className="flex items-center gap-2">
            {statusMsg.error ? <AlertCircle size={15} /> : <CheckCircle2 size={15} />}
            <span className="font-medium">{statusMsg.text}</span>
          </div>
          {statusMsg.driveUrl && (
            <a
              href={statusMsg.driveUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex items-center gap-1 font-bold underline hover:opacity-80"
            >
              <span>Voir sur Drive</span>
              <ExternalLink size={12} />
            </a>
          )}
        </div>
      )}

      {/* Tableau du DQE / BPU */}
      <div className="space-y-4">
        {(data.chapitres || []).map((chap, chapIdx) => {
          const chapKey = `chap-${chapIdx}`;
          const isCollapsed = collapsedChapters[chapKey];
          return (
            <div
              key={chapIdx}
              className="bg-white border border-slate-200 rounded-2xl shadow-sm overflow-hidden transition-all"
            >
              {/* En-tête du Chapitre */}
              <div
                onClick={() => toggleChapter(chapKey)}
                className="bg-slate-50 hover:bg-slate-100/80 p-4 border-b border-slate-200 flex items-center justify-between cursor-pointer transition-colors"
              >
                <div className="flex items-center gap-2.5">
                  <span className="text-slate-400">
                    {isCollapsed ? <ChevronRight size={16} /> : <ChevronDown size={16} />}
                  </span>
                  <div>
                    <h3 className="text-xs font-black uppercase tracking-wider text-slate-800">
                      {chap.numero || `CHAPITRE ${chapIdx + 1}`} : {chap.titre}
                    </h3>
                    <span className="text-[11px] text-slate-500 font-medium">
                      {chap.items.length} prestation(s) chiffrée(s)
                    </span>
                  </div>
                </div>

                <div className="flex items-center gap-3">
                  <div className="text-right">
                    <span className="text-[10px] text-slate-400 uppercase font-semibold block">Sous-Total Chapitre</span>
                    <span className="text-xs font-black text-indigo-700">
                      {formatCurrency(chap.total_chapitre_ht)}
                    </span>
                  </div>
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      handleAddItem(chapIdx);
                    }}
                    className="p-1.5 text-slate-500 hover:text-indigo-600 hover:bg-indigo-50 rounded-lg transition-colors"
                    title="Ajouter un article de prix à ce chapitre"
                  >
                    <Plus size={14} />
                  </button>
                </div>
              </div>

              {/* Lignes d'articles de prix */}
              {!isCollapsed && (
                <div className="overflow-x-auto">
                  <table className="w-full text-left text-xs border-collapse">
                    <thead>
                      <tr className="bg-slate-100/60 text-slate-600 font-bold border-b border-slate-200">
                        <th className="py-2.5 px-3 w-16">N° PRIX</th>
                        <th className="py-2.5 px-3">DÉSIGNATION DES TRAVAUX</th>
                        <th className="py-2.5 px-3 w-16 text-center">UNITÉ</th>
                        {viewMode === "DQE" ? (
                          <>
                            <th className="py-2.5 px-3 w-28 text-right">QUANTITÉ</th>
                            <th className="py-2.5 px-3 w-36 text-right">PRIX UNITAIRE HT</th>
                            <th className="py-2.5 px-3 w-36 text-right font-black text-slate-900">MONTANT TOTAL HT</th>
                          </>
                        ) : (
                          <>
                            <th className="py-2.5 px-3 w-36 text-right">PRIX EN CHIFFRES HT</th>
                            <th className="py-2.5 px-3">PRIX EN TOUTES LETTRES</th>
                          </>
                        )}
                        <th className="py-2.5 px-2 w-10"></th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-100">
                      {chap.items.map((it, itemIdx) => (
                        <tr key={itemIdx} className="hover:bg-indigo-50/20 transition-colors">
                          {/* N° Prix */}
                          <td className="py-2.5 px-3 font-mono font-bold text-slate-600">
                            {it.numero_prix || `${chapIdx + 1}.${itemIdx + 1}`}
                          </td>

                          {/* Libellé */}
                          <td className="py-2.5 px-3">
                            <input
                              type="text"
                              value={it.designation}
                              onChange={(e) => handleDesignationChange(chapIdx, itemIdx, e.target.value)}
                              className="w-full bg-transparent hover:bg-white focus:bg-white border border-transparent hover:border-slate-200 focus:border-indigo-400 rounded-lg px-2 py-1 text-slate-800 transition-colors"
                            />
                          </td>

                          {/* Unité */}
                          <td className="py-2.5 px-3 text-center">
                            <span className="px-2 py-0.5 rounded-md bg-slate-100 font-mono text-[11px] font-semibold text-slate-700">
                              {it.unite || "u"}
                            </span>
                          </td>

                          {viewMode === "DQE" ? (
                            <>
                              {/* Quantité */}
                              <td className="py-2.5 px-3 text-right">
                                <input
                                  type="number"
                                  step="any"
                                  value={it.quantite}
                                  onChange={(e) => handleQuantityChange(chapIdx, itemIdx, parseFloat(e.target.value) || 0)}
                                  className="w-24 text-right bg-transparent hover:bg-white focus:bg-white border border-transparent hover:border-slate-200 focus:border-indigo-400 rounded-lg px-2 py-1 font-mono text-slate-700 transition-colors"
                                />
                              </td>

                              {/* Prix Unitaire */}
                              <td className="py-2.5 px-3 text-right">
                                <div className="relative inline-block w-32">
                                  <input
                                    type="number"
                                    step="any"
                                    value={it.prix_unitaire || ""}
                                    placeholder="0"
                                    onChange={(e) => handlePriceChange(chapIdx, itemIdx, parseFloat(e.target.value) || 0)}
                                    className="w-full text-right bg-white border border-slate-200 focus:border-indigo-500 focus:ring-1 focus:ring-indigo-500 rounded-lg px-2 py-1 font-mono font-bold text-indigo-700 shadow-xs"
                                  />
                                </div>
                              </td>

                              {/* Montant Total HT */}
                              <td className="py-2.5 px-3 text-right font-mono font-bold text-slate-900">
                                {new Intl.NumberFormat("fr-FR").format(Math.round(it.prix_total_ht || 0))}
                              </td>
                            </>
                          ) : (
                            <>
                              {/* BPU : Prix Unitaire en Chiffres */}
                              <td className="py-2.5 px-3 text-right">
                                <div className="relative inline-block w-32">
                                  <input
                                    type="number"
                                    step="any"
                                    value={it.prix_unitaire || ""}
                                    placeholder="0"
                                    onChange={(e) => handlePriceChange(chapIdx, itemIdx, parseFloat(e.target.value) || 0)}
                                    className="w-full text-right bg-white border border-slate-200 focus:border-indigo-500 focus:ring-1 focus:ring-indigo-500 rounded-lg px-2 py-1 font-mono font-bold text-indigo-700 shadow-xs"
                                  />
                                </div>
                              </td>

                              {/* BPU : Prix en lettres */}
                              <td className="py-2.5 px-3 text-slate-600 italic text-[11px]">
                                {it.prix_lettres || (it.prix_unitaire > 0 ? "Calculé automatiquement" : "—")}
                              </td>
                            </>
                          )}

                          {/* Action suppression */}
                          <td className="py-2.5 px-2 text-right">
                            <button
                              type="button"
                              onClick={() => handleDeleteItem(chapIdx, itemIdx)}
                              className="p-1 text-slate-300 hover:text-rose-600 rounded-md transition-colors"
                              title="Supprimer cette ligne"
                            >
                              <Trash2 size={13} />
                            </button>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          );
        })}
      </div>

      {/* Pied de récapitulation final */}
      <div className="bg-white border border-slate-200 rounded-2xl p-6 shadow-sm space-y-3">
        <h4 className="text-xs font-black uppercase tracking-wider text-slate-500 flex items-center gap-2">
          <FileSpreadsheet size={16} className="text-emerald-600" />
          Récapitulatif Financier Officiel de la Soumission
        </h4>
        <div className="divide-y divide-slate-100 text-xs">
          <div className="py-2.5 flex justify-between items-center">
            <span className="text-slate-600 font-medium">Total Général Hors Taxes (HT)</span>
            <span className="font-mono font-bold text-slate-800 text-sm">{formatCurrency(data.total_ht)}</span>
          </div>
          <div className="py-2.5 flex justify-between items-center">
            <span className="text-slate-600 font-medium">TVA applicable ({data.taux_tva || 18}%)</span>
            <span className="font-mono font-semibold text-slate-700">{formatCurrency(data.total_tva)}</span>
          </div>
          <div className="py-3 flex justify-between items-center text-sm font-black bg-indigo-50/50 px-3 rounded-xl border border-indigo-100">
            <span className="text-indigo-950 font-bold">MONTANT TOTAL TOUTES TAXES COMPRISES (TTC)</span>
            <span className="font-mono text-base text-indigo-900">{formatCurrency(data.total_ttc)}</span>
          </div>
        </div>
      </div>
    </div>
  );
}
