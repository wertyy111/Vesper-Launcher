import { useEffect, useMemo, useState } from 'react';
import { photinoBridge } from '../../bridge';

interface SearchModItem {
  projectId: string;
  slug?: string;
  displayName: string;
  summary?: string;
  iconUrl?: string;
}

interface StagedMod {
  projectId: string;
  slug: string;
  displayName: string;
  contentKind: 'mod' | 'resourcepack' | 'shader';
  addedForVersion: string;
  addedForLoader: string;
}

const BUILDER_CATEGORIES: Array<{ label: string; category: string; kind: 'mod' | 'resourcepack' | 'shader' }> = [
  { label: 'Моды', category: 'Моды', kind: 'mod' },
  { label: 'Ресурспаки', category: 'Ресурспаки', kind: 'resourcepack' },
  { label: 'Шейдеры', category: 'Шейдеры', kind: 'shader' }
];

interface ConflictIssue {
  level: 'error' | 'warn' | 'info';
  text: string;
}

const INCOMPATIBLE_PAIRS: Array<[string, string, string]> = [
  ['sodium', 'optifine', 'Sodium и OptiFine несовместимы'],
  ['sodium', 'rubidium', 'Sodium и Rubidium дублируют друг друга'],
  ['sodium', 'embeddium', 'Sodium и Embeddium дублируют друг друга'],
  ['iris', 'optifine', 'Iris Shaders конфликтует с OptiFine'],
  ['lithium', 'canary', 'Lithium и Canary делают одно и то же'],
  ['lithium', 'radium', 'Lithium и Radium несовместимы'],
  ['jei', 'rei', 'JEI и Roughly Enough Items (REI) могут конфликтовать'],
  ['jei', 'emi', 'JEI и EMI лучше не ставить вместе без нужды']
];

function analyzeConflicts(staged: StagedMod[], mcVersion: string, loader: string): ConflictIssue[] {
  const issues: ConflictIssue[] = [];
  const modItems = staged.filter((m) => m.contentKind === 'mod');
  const shaderItems = staged.filter((m) => m.contentKind === 'shader');

  if (loader === 'vanilla' && modItems.length > 0) {
    issues.push({
      level: 'error',
      text: 'Ванильный клиент не загружает моды — выберите Fabric, Forge или NeoForge.'
    });
  }

  for (const mod of modItems) {
    if (mod.addedForLoader !== loader || mod.addedForVersion !== mcVersion) {
      issues.push({
        level: 'warn',
        text: `«${mod.displayName}» добавлен под ${mod.addedForLoader} ${mod.addedForVersion} — проверьте совместимость с ${loader} ${mcVersion}.`
      });
    }
  }

  const tokens = modItems.map((m) => `${m.slug} ${m.displayName}`.toLowerCase());
  for (const [a, b, msg] of INCOMPATIBLE_PAIRS) {
    const hasA = tokens.some((t) => t.includes(a));
    const hasB = tokens.some((t) => t.includes(b));
    if (hasA && hasB) {
      issues.push({ level: 'error', text: msg });
    }
  }

  if (shaderItems.length > 0 && loader !== 'vanilla') {
    const hasShaderMod = tokens.some((t) => t.includes('iris') || t.includes('oculus') || t.includes('optifine'));
    if (!hasShaderMod) {
      issues.push({
        level: 'info',
        text: 'Для запуска шейдеров добавьте Iris Shaders (Fabric/NeoForge) или Oculus (Forge).'
      });
    }
  }

  if (loader === 'fabric' && modItems.length > 0) {
    const hasFabricApi = tokens.some((t) => t.includes('fabric-api') || t.includes('fabric api'));
    if (!hasFabricApi) {
      issues.push({
        level: 'info',
        text: 'Для большинства Fabric-модов требуется Fabric API — при желании добавьте его из списка слева.'
      });
    }
  }

  return issues;
}

interface CompatibilityReport {
  compatible: boolean;
  missingMods?: Array<{ projectId: string; name: string }>;
  conflicts?: string[];
  requiredDeps?: Array<{ projectId: string; name: string }>;
  checkedCount?: number;
}

export function PackBuilderPanel({ onBack }: { onBack: () => void }) {
  const [name, setName] = useState('');
  const [mcVersion, setMcVersion] = useState('1.21.1');
  const [loader, setLoader] = useState('fabric');
  const [builderCategory, setBuilderCategory] = useState<'Моды' | 'Ресурспаки' | 'Шейдеры'>('Моды');
  const [query, setQuery] = useState('');
  const [results, setResults] = useState<SearchModItem[]>([]);
  const [searching, setSearching] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [hasMore, setHasMore] = useState(false);
  const [totalHits, setTotalHits] = useState(0);
  const [staged, setStaged] = useState<StagedMod[]>([]);
  const [checkingCompat, setCheckingCompat] = useState(false);
  const [compatReport, setCompatReport] = useState<CompatibilityReport | null>(null);

  useEffect(() => {
    const rt = (window as any).runtime;
    if (!rt?.EventsOn) return;
    const offResults = rt.EventsOn('vesper:packbuilder_results', (data: any) => {
      const incoming = Array.isArray(data?.items) ? data.items : [];
      const off = Number(data?.offset || 0);
      setSearching(false);
      setLoadingMore(false);
      setHasMore(!!data?.hasMore);
      if (typeof data?.totalHits === 'number') {
        setTotalHits(data.totalHits);
      }
      if (off > 0) {
        setResults((prev) => {
          const seen = new Set(prev.map((p) => p.projectId));
          const merged = [...prev];
          for (const it of incoming) {
            if (it?.projectId && !seen.has(it.projectId)) {
              seen.add(it.projectId);
              merged.push(it);
            }
          }
          return merged;
        });
      } else {
        setResults(incoming);
      }
    });
    const offCheck = rt.EventsOn('vesper:packbuilder_check', (report: CompatibilityReport) => {
      setCheckingCompat(false);
      setCompatReport(report ?? null);
    });
    return () => {
      if (typeof offResults === 'function') offResults();
      if (typeof offCheck === 'function') offCheck();
    };
  }, []);

  useEffect(() => {
    if (loader === 'vanilla' && builderCategory === 'Моды') {
      setResults([]);
      setSearching(false);
      setLoadingMore(false);
      setHasMore(false);
      setTotalHits(0);
      return;
    }
    setSearching(true);
    setLoadingMore(false);
    const timer = window.setTimeout(() => {
      photinoBridge.sendCommand('packbuilder.search', {
        query,
        mcVersion,
        loader,
        category: builderCategory,
        offset: 0
      });
    }, 260);
    return () => window.clearTimeout(timer);
  }, [query, mcVersion, loader, builderCategory]);

  const loadMoreMods = () => {
    if (loadingMore || searching || !hasMore || (loader === 'vanilla' && builderCategory === 'Моды')) return;
    setLoadingMore(true);
    photinoBridge.sendCommand('packbuilder.search', {
      query,
      mcVersion,
      loader,
      category: builderCategory,
      offset: results.length
    });
  };

  useEffect(() => {
    const modIds = staged.filter((m) => m.contentKind === 'mod').map((m) => m.projectId);
    if (modIds.length === 0 || loader === 'vanilla') {
      setCheckingCompat(false);
      setCompatReport(null);
      return;
    }
    setCheckingCompat(true);
    const timer = window.setTimeout(() => {
      photinoBridge.sendCommand('packbuilder.check', {
        mcVersion,
        loader,
        modIds
      });
    }, 220);
    return () => window.clearTimeout(timer);
  }, [staged, mcVersion, loader]);

  const conflicts = useMemo(() => {
    const list = [...analyzeConflicts(staged, mcVersion, loader)];
    if (compatReport?.missingMods?.length) {
      for (const m of compatReport.missingMods) {
        list.push({
          level: 'error',
          text: `Мод «${m.name}» не имеет версии для ${mcVersion} (${loader}).`
        });
      }
    }
    if (compatReport?.conflicts?.length) {
      for (const c of compatReport.conflicts) {
        list.push({ level: 'error', text: c });
      }
    }
    if (compatReport?.requiredDeps?.length) {
      const names = compatReport.requiredDeps.map((d) => d.name).join(', ');
      list.push({
        level: 'info',
        text: `Будут автоматически докачаны зависимости: ${names}`
      });
    }
    return list;
  }, [staged, mcVersion, loader, compatReport]);
  const hasBlockingError = conflicts.some((c) => c.level === 'error');

  const activeKind = BUILDER_CATEGORIES.find((c) => c.category === builderCategory)?.kind ?? 'mod';

  const toggleStage = (item: SearchModItem) => {
    setStaged((prev) => {
      if (prev.some((m) => m.projectId === item.projectId)) {
        return prev.filter((m) => m.projectId !== item.projectId);
      }
      return [
        ...prev,
        {
          projectId: item.projectId,
          slug: String(item.slug || item.displayName || '').toLowerCase(),
          displayName: item.displayName,
          contentKind: activeKind,
          addedForVersion: mcVersion,
          addedForLoader: loader
        }
      ];
    });
  };

  const handleCreate = () => {
    const clean = name.trim();
    if (!clean || hasBlockingError) return;
    photinoBridge.sendCommand('main.createCustomPack', {
      name: clean,
      mcVersion,
      loader,
      items: staged.map((m) => ({ projectId: m.projectId, contentKind: m.contentKind }))
    });
    onBack();
  };

  return (
    <div className="packbuilder-shell">
      <div className="panel-header">
        <div className="packbuilder-title-row">
          <button className="subtle-button compact" type="button" onClick={onBack}>
            ← Назад
          </button>
          <div>
            <h2>Создать сборку</h2>
            <p className="panel-subtitle">Изолированная папка и проверка совместимости модов до запуска</p>
          </div>
        </div>
      </div>

      <div className="packbuilder-meta-grid">
        <input
          className="launcher-input"
          type="text"
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder="Название сборки (например, Survival+)..."
        />
        <select className="launcher-select" value={mcVersion} onChange={(e) => setMcVersion(e.target.value)}>
          <option value="1.21.4">Minecraft 1.21.4</option>
          <option value="1.21.1">Minecraft 1.21.1</option>
          <option value="1.20.4">Minecraft 1.20.4</option>
          <option value="1.20.1">Minecraft 1.20.1</option>
          <option value="1.19.2">Minecraft 1.19.2</option>
          <option value="1.18.2">Minecraft 1.18.2</option>
          <option value="1.16.5">Minecraft 1.16.5</option>
          <option value="1.12.2">Minecraft 1.12.2</option>
        </select>
        <select className="launcher-select" value={loader} onChange={(e) => setLoader(e.target.value)}>
          <option value="fabric">Fabric</option>
          <option value="forge">Forge</option>
          <option value="neoforge">NeoForge</option>
          <option value="vanilla">Vanilla</option>
        </select>
      </div>

      <div className="packbuilder-columns">
        <div className="packbuilder-pane">
          <div className="packbuilder-pane-head">
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: '.5rem' }}>
              <strong>Контент ({mcVersion} • {loader})</strong>
              <div style={{ display: 'flex', gap: '.25rem' }}>
                {BUILDER_CATEGORIES.map((tab) => (
                  <button
                    key={tab.category}
                    type="button"
                    className={builderCategory === tab.category ? 'primary-button compact' : 'subtle-button compact'}
                    onClick={() => setBuilderCategory(tab.category as 'Моды' | 'Ресурспаки' | 'Шейдеры')}
                  >
                    {tab.label}
                  </button>
                ))}
              </div>
            </div>
            <input
              className="launcher-input"
              type="text"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={`Поиск: ${builderCategory.toLowerCase()} на Modrinth...`}
              disabled={loader === 'vanilla' && builderCategory === 'Моды'}
            />
          </div>

          <div
            className="packbuilder-list"
            onScroll={(e) => {
              const el = e.currentTarget;
              if (el.scrollHeight - el.scrollTop - el.clientHeight < 140) {
                loadMoreMods();
              }
            }}
          >
            {loader === 'vanilla' && builderCategory === 'Моды' ? (
              <div className="packbuilder-empty">Для ванильного клиента моды не поддерживаются. Выберите Fabric, Forge или NeoForge (но ресурспаки можно добавить!).</div>
            ) : searching && results.length === 0 ? (
              <div className="packbuilder-empty">Поиск совместимых модов...</div>
            ) : results.length === 0 ? (
              <div className="packbuilder-empty">Ничего не найдено для {mcVersion} ({loader}).</div>
            ) : (
              results.map((item) => {
                const added = staged.some((m) => m.projectId === item.projectId);
                return (
                  <div key={item.projectId} className="packbuilder-mod-item">
                    {item.iconUrl ? (
                      <img className="packbuilder-mod-icon" src={item.iconUrl} alt="" />
                    ) : (
                      <span className="packbuilder-mod-icon placeholder" />
                    )}
                    <div className="packbuilder-mod-info">
                      <strong>{item.displayName}</strong>
                      <small>{item.summary || 'Совместим с ' + mcVersion}</small>
                    </div>
                    <button
                      type="button"
                      className={added ? 'primary-button compact' : 'subtle-button compact'}
                      onClick={() => toggleStage(item)}
                    >
                      {added ? '✓ Добавлен' : '+ Добавить'}
                    </button>
                  </div>
                );
              })
            )}
            {hasMore && results.length > 0 ? (
              <button
                type="button"
                className="subtle-button compact"
                style={{ alignSelf: 'center', marginTop: '.25rem' }}
                disabled={loadingMore}
                onClick={loadMoreMods}
              >
                {loadingMore ? 'Загрузка...' : `Загрузить ещё (${results.length}${totalHits > results.length ? ` из ${totalHits}` : ''})`}
              </button>
            ) : null}
          </div>
        </div>

        <div className="packbuilder-pane">
          <div className="packbuilder-pane-head">
            <strong>Выбранные моды ({staged.length})</strong>
          </div>

          <div className="packbuilder-conflicts">
            {checkingCompat ? (
              <div className="packbuilder-status info">Проверка совместимости и зависимостей на Modrinth...</div>
            ) : conflicts.length === 0 ? (
              <div className="packbuilder-status ok">Конфликтов не обнаружено — сборка совместима</div>
            ) : (
              conflicts.map((issue, idx) => (
                <div key={idx} className={`packbuilder-status ${issue.level}`}>
                  {issue.text}
                </div>
              ))
            )}
          </div>

          <div
            className="packbuilder-list"
            onScroll={(e) => {
              const el = e.currentTarget;
              if (el.scrollHeight - el.scrollTop - el.clientHeight < 140) {
                loadMoreMods();
              }
            }}
          >
            {staged.length === 0 ? (
              <div className="packbuilder-empty">Добавьте моды слева или создайте чистую сборку с нуля.</div>
            ) : (
              staged.map((mod) => (
                <div key={mod.projectId} className="minimal-mod-row">
                  <span className="minimal-mod-name">
                    {mod.displayName}{' '}
                    <small style={{ opacity: 0.7 }}>
                      ({mod.contentKind === 'shader' ? 'шейдер' : mod.contentKind === 'resourcepack' ? 'ресурспак' : 'мод'})
                    </small>
                  </span>
                  <button
                    type="button"
                    className="minimal-mod-del"
                    onClick={() => setStaged((prev) => prev.filter((m) => m.projectId !== mod.projectId))}
                    aria-label={`Убрать ${mod.displayName}`}
                  >
                    ×
                  </button>
                </div>
              ))
            )}
          </div>

          <button
            className="primary-button"
            type="button"
            disabled={!name.trim() || hasBlockingError}
            onClick={handleCreate}
          >
            Создать сборку{staged.length > 0 ? ` (${staged.length} мод.)` : ''}
          </button>
        </div>
      </div>
    </div>
  );
}
