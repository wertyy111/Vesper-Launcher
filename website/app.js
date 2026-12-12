(() => {
  const RELEASE_FALLBACK_VERSION = 'v1.0.77';
  const LATEST_RELEASE_DOWNLOAD_BASE = 'https://github.com/wertyy111/Vesper-Launcher/releases/latest/download';
  const LATEST_RELEASE_API = 'https://api.github.com/repos/wertyy111/Vesper-Launcher/releases/latest';

  const fallbackAssets = {
    'windows-exe': `${LATEST_RELEASE_DOWNLOAD_BASE}/VesperLauncher-windows-amd64.exe`,
    'windows-zip': `${LATEST_RELEASE_DOWNLOAD_BASE}/VesperLauncher-windows-amd64.zip`,
    'darwin-arm64': `${LATEST_RELEASE_DOWNLOAD_BASE}/VesperLauncher-darwin-arm64.dmg`,
    'darwin-amd64': `${LATEST_RELEASE_DOWNLOAD_BASE}/VesperLauncher-darwin-amd64.dmg`,
    'linux-appimage': `${LATEST_RELEASE_DOWNLOAD_BASE}/VesperLauncher-linux-amd64.AppImage`,
    'linux-deb': `${LATEST_RELEASE_DOWNLOAD_BASE}/vesper-launcher_1.0.77_amd64.deb`,
    'linux-bin': `${LATEST_RELEASE_DOWNLOAD_BASE}/VesperLauncher-linux-amd64`,
    'linux-tgz': `${LATEST_RELEASE_DOWNLOAD_BASE}/VesperLauncher-linux-amd64.tar.gz`,
  };

  let activeReleaseTag = RELEASE_FALLBACK_VERSION;

  const translations = {
    ru: {
      pageTitle: 'Vesper Launcher — Минималистичный лаунчер для Minecraft',
      'a11y.skip': 'Перейти к содержимому',
      'nav.overview': 'Обзор',
      'nav.features': 'Возможности',
      'nav.download': 'Скачать',
      'hero.title': 'Minecraft,\nбез лишнего шума.',
      'hero.subtitle':
        'Лёгкий лаунчер на Go с интерфейсом Liquid Glass, автообновлением перед запуском, облачными скинами и поддержкой модов в один клик.',
      'hero.cta': 'Скачать для',
      'hero.preview': 'Смотреть интерфейс',
      'preview.profiles': 'ПРОФИЛИ',
      'preview.ready': 'ГОТОВ',
      'preview.running': 'ЗАПУЩЕН',
      'preview.version': 'ВЕРСИЯ',
      'preview.mods': 'МОДЫ',
      'preview.ram': 'ПАМЯТЬ',
      'preview.java': 'JAVA',
      'preview.idle': 'Ожидание запуска...',
      'preview.launch': 'Запустить',
      'preview.launching': 'Запуск...',
      'preview.step1': 'Проверка окружения JVM...',
      'preview.step2': 'Синхронизация скина и модов...',
      'preview.step3': 'Игра запущена. Приятной сессии.',
      'features.heading': 'Ничего лишнего. Только суть.',
      'features.f1.title': 'Ядро на Go & автообновление',
      'features.f1.desc':
        'Лёгкий бинарный файл без .NET-рантайма и тяжёлого Electron. Быстрый старт и проверка обновлений прямо перед открытием лаунчера.',
      'features.f2.title': 'Все загрузчики и патчер 1.16.5',
      'features.f2.desc':
        'Автоустановка Vanilla, Fabric, Forge, NeoForge и OptiFine, включая встроенный патчер OptiFine 1.16.5 и подбор нужной версии Java.',
      'features.f3.title': 'Аккаунты, скины и друзья',
      'features.f3.desc':
        'Облачный профиль Vesper на Cloudflare Workers с синхронизацией скинов, системой друзей, а также вход через Microsoft OAuth и Ely.by.',
      'features.f4.title': 'Моды и открытый код',
      'features.f4.desc':
        'Встроенный каталог Modrinth и CurseForge для модов, ресурс-паков и шейдеров. Исходный код полностью открыт под лицензией MIT.',
      'download.title': 'Готовы к запуску?',
      'download.desc':
        'Выберите свою платформу. Автоматические обновления и встроенная проверка Java уже внутри.',
      'download.allReleases': 'Все релизы на GitHub →',
      'footer.disclaimer': 'Не является официальным продуктом Mojang.',
      'footer.mist': 'Эффект:',
      'footer.mistOn': 'вкл',
      'footer.mistOff': 'выкл',
    },
    en: {
      pageTitle: 'Vesper Launcher — Minimalist Minecraft Launcher',
      'a11y.skip': 'Skip to content',
      'nav.overview': 'Overview',
      'nav.features': 'Features',
      'nav.download': 'Download',
      'hero.title': 'Minecraft,\nstripped to essentials.',
      'hero.subtitle':
        'Lightweight Go launcher with Liquid Glass visuals, startup auto-updates, cloud skins, and one-click mod installation.',
      'hero.cta': 'Download for',
      'hero.preview': 'Preview interface',
      'preview.profiles': 'PROFILES',
      'preview.ready': 'READY',
      'preview.running': 'RUNNING',
      'preview.version': 'VERSION',
      'preview.mods': 'MODS',
      'preview.ram': 'MEMORY',
      'preview.java': 'JAVA',
      'preview.idle': 'Waiting to launch...',
      'preview.launch': 'Launch',
      'preview.launching': 'Launching...',
      'preview.step1': 'Verifying JVM runtime...',
      'preview.step2': 'Syncing skin & mods...',
      'preview.step3': 'Instance running. Enjoy your session.',
      'features.heading': 'Nothing extra. Just the core.',
      'features.f1.title': 'Go core & auto-updater',
      'features.f1.desc':
        'Single native binary without heavy .NET or Electron overhead. Instant startup with background update check before opening the launcher.',
      'features.f2.title': 'All loaders & 1.16.5 patcher',
      'features.f2.desc':
        'Built-in Vanilla, Fabric, Forge, NeoForge, and OptiFine installer, including an automated OptiFine 1.16.5 patcher and Java version matching.',
      'features.f3.title': 'Accounts, skins & friends',
      'features.f3.desc':
        'Vesper cloud profiles backed by Cloudflare Workers with skin sync and friends list, alongside Microsoft OAuth and Ely.by support.',
      'features.f4.title': 'Mods & open source',
      'features.f4.desc':
        'Built-in Modrinth and CurseForge browser for mods, resource packs, and shaders. Open-source MIT codebase on GitHub.',
      'download.title': 'Ready to launch?',
      'download.desc':
        'Choose your platform. Automatic updates and built-in Java runtime detection included.',
      'download.allReleases': 'All GitHub releases →',
      'footer.disclaimer': 'Not an official Mojang product.',
      'footer.mist': 'Effect:',
      'footer.mistOn': 'on',
      'footer.mistOff': 'off',
    },
  };

  let currentLang = 'ru';

  function syncReleaseTagText() {
    const heroBadge = document.getElementById('release-version-badge');
    const downloadTag = document.getElementById('download-release-tag');
    if (heroBadge) heroBadge.textContent = activeReleaseTag;
    if (downloadTag) {
      downloadTag.textContent = currentLang === 'ru'
        ? `РЕЛИЗ ${activeReleaseTag}`
        : `RELEASE ${activeReleaseTag}`;
    }
  }

  function applyLanguage(lang) {
    currentLang = lang;
    const dict = translations[lang];
    document.documentElement.lang = lang;
    document.title = dict.pageTitle;

    document.querySelectorAll('[data-i18n]').forEach((el) => {
      const key = el.getAttribute('data-i18n');
      if (dict[key] !== undefined) {
        if (key === 'hero.title') {
          el.style.whiteSpace = 'pre-line';
        }
        el.textContent = dict[key];
      }
    });

    document.querySelectorAll('.lang-option').forEach((opt) => {
      opt.classList.toggle('is-active', opt.dataset.lang === lang);
    });

    syncReleaseTagText();
    syncMistLabel();
  }

  const langToggle = document.getElementById('lang-toggle');
  if (langToggle) {
    langToggle.addEventListener('click', () => {
      applyLanguage(currentLang === 'ru' ? 'en' : 'ru');
    });
  }

  // OS & Architecture Detection -> direct download link
  function detectOS() {
    const ua = navigator.userAgent.toLowerCase();
    const platform = (navigator.userAgentData?.platform || navigator.platform || '').toLowerCase();
    if (platform.includes('mac') || ua.includes('macintosh')) return 'macOS';
    if (platform.includes('linux') || ua.includes('linux')) return 'Linux';
    return 'Windows';
  }

  function getPrimaryAssetKeyForOS(os) {
    if (os === 'Linux') return 'linux-appimage';
    if (os === 'macOS') {
      const arch = String(navigator.userAgentData?.architecture || '').toLowerCase();
      return arch === 'x86' ? 'darwin-amd64' : 'darwin-arm64';
    }
    return 'windows-exe';
  }

  const detectedOS = detectOS();
  const osLabel = document.getElementById('detected-os-label');
  const heroDownloadBtn = document.getElementById('hero-download-btn');
  const primaryHeroKey = getPrimaryAssetKeyForOS(detectedOS);

  if (osLabel) osLabel.textContent = detectedOS;
  if (heroDownloadBtn && fallbackAssets[primaryHeroKey]) {
    heroDownloadBtn.href = fallbackAssets[primaryHeroKey];
  }

  document.querySelectorAll('.platform-card').forEach((card) => {
    if (card.dataset.os === detectedOS) {
      card.classList.add('is-highlighted');
    }
  });

  function formatMb(bytes) {
    if (!bytes || bytes <= 0) return '';
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

  async function hydrateLatestRelease() {
    try {
      const resp = await fetch(LATEST_RELEASE_API, {
        headers: { Accept: 'application/vnd.github+json' },
      });
      if (!resp.ok) return;
      const release = await resp.json();
      if (release?.tag_name) {
        activeReleaseTag = release.tag_name;
        syncReleaseTagText();
      }

      const byName = new Map();
      (release?.assets || []).forEach((asset) => {
        if (asset?.name && asset?.browser_download_url) {
          byName.set(asset.name, asset);
        }
      });

      const mapping = {
        'windows-exe': 'VesperLauncher-windows-amd64.exe',
        'windows-zip': 'VesperLauncher-windows-amd64.zip',
        'darwin-arm64': 'VesperLauncher-darwin-arm64.dmg',
        'darwin-amd64': 'VesperLauncher-darwin-amd64.dmg',
        'linux-appimage': 'VesperLauncher-linux-amd64.AppImage',
        'linux-bin': 'VesperLauncher-linux-amd64',
        'linux-tgz': 'VesperLauncher-linux-amd64.tar.gz',
      };

      const debAsset = (release?.assets || []).find((a) => /\.deb$/i.test(a?.name || ''));
      if (debAsset?.browser_download_url) {
        document.querySelectorAll('[data-asset="linux-deb"]').forEach((link) => {
          link.href = debAsset.browser_download_url;
        });
      }

      Object.entries(mapping).forEach(([key, assetName]) => {
        const asset = byName.get(assetName);
        if (!asset) return;
        document.querySelectorAll(`[data-asset="${key}"]`).forEach((link) => {
          link.href = asset.browser_download_url;
        });
        if (key === primaryHeroKey && heroDownloadBtn) {
          heroDownloadBtn.href = asset.browser_download_url;
        }
        const sizeLabel = document.querySelector(`[data-size-target="${key}"]`);
        const mb = formatMb(asset.size);
        if (sizeLabel && mb && !sizeLabel.dataset.hasSize) {
          sizeLabel.textContent = `${sizeLabel.textContent} · ${mb}`;
          sizeLabel.dataset.hasSize = '1';
        }
      });
    } catch {
      // Static latest redirect URLs stay active even if GitHub API is rate-limited.
    }
  }

  // Interactive Launcher Preview
  const profiles = {
    vanilla: {
      title: 'Vanilla+',
      loader: 'FABRIC 0.16.10',
      version: '1.21.4',
      mods: '14',
      ram: '4096 MB',
      java: 'Temurin 21',
    },
    optifine1165: {
      title: 'ForgeOptiFine',
      loader: 'FORGE 36.2.42 + OPTIFINE G6',
      version: '1.16.5',
      mods: '32',
      ram: '4096 MB',
      java: 'Temurin 8',
    },
    create: {
      title: 'Create: NeoForge',
      loader: 'NEOFORGE 21.1',
      version: '1.21.1',
      mods: '86',
      ram: '6144 MB',
      java: 'Temurin 21',
    },
  };

  const previewTitle = document.getElementById('preview-title');
  const previewLoader = document.getElementById('preview-loader');
  const previewVersion = document.getElementById('preview-version');
  const previewMods = document.getElementById('preview-mods');
  const previewRam = document.getElementById('preview-ram');
  const previewJava = document.getElementById('preview-java');
  const previewLog = document.getElementById('preview-log');
  const previewStatus = document.getElementById('preview-status');
  const launchBtn = document.getElementById('preview-launch-btn');

  let launchTimers = [];

  function resetLaunchState() {
    launchTimers.forEach(clearTimeout);
    launchTimers = [];
    if (!launchBtn || !previewLog || !previewStatus) return;
    launchBtn.disabled = false;
    launchBtn.querySelector('span').textContent = translations[currentLang]['preview.launch'];
    previewStatus.textContent = translations[currentLang]['preview.ready'];
    previewLog.textContent = translations[currentLang]['preview.idle'];
  }

  document.querySelectorAll('.profile-item').forEach((btn) => {
    btn.addEventListener('click', () => {
      const data = profiles[btn.dataset.profile];
      if (!data) return;

      document.querySelectorAll('.profile-item').forEach((item) => {
        const active = item === btn;
        item.classList.toggle('is-active', active);
        item.setAttribute('aria-selected', String(active));
      });

      previewTitle.textContent = data.title;
      previewLoader.textContent = data.loader;
      previewVersion.textContent = data.version;
      previewMods.textContent = data.mods;
      previewRam.textContent = data.ram;
      previewJava.textContent = data.java;

      resetLaunchState();
    });
  });

  if (launchBtn) {
    launchBtn.addEventListener('click', () => {
      const dict = translations[currentLang];
      launchBtn.disabled = true;
      launchBtn.querySelector('span').textContent = dict['preview.launching'];
      previewLog.textContent = dict['preview.step1'];

      launchTimers.push(
        setTimeout(() => {
          previewLog.textContent = translations[currentLang]['preview.step2'];
        }, 650)
      );

      launchTimers.push(
        setTimeout(() => {
          previewStatus.textContent = translations[currentLang]['preview.running'];
          previewLog.textContent = translations[currentLang]['preview.step3'];
        }, 1400)
      );

      launchTimers.push(
        setTimeout(() => {
          resetLaunchState();
        }, 4200)
      );
    });
  }

  // Mist Toggle
  const mistToggle = document.getElementById('mist-toggle');
  const mistState = document.getElementById('mist-state');

  function syncMistLabel() {
    if (!mistState || !window.VesperMist) return;
    const paused = window.VesperMist.isPaused();
    const dict = translations[currentLang];
    mistState.textContent = paused ? dict['footer.mistOff'] : dict['footer.mistOn'];
    mistToggle.setAttribute('aria-pressed', String(paused));
  }

  if (mistToggle) {
    mistToggle.addEventListener('click', () => {
      if (window.VesperMist) {
        window.VesperMist.toggle();
        syncMistLabel();
      }
    });
  }

  // Reveal sections on scroll (respecting reduced motion)
  const reveals = document.querySelectorAll('.reveal');
  if ('IntersectionObserver' in window) {
    const observer = new IntersectionObserver(
      (entries) => {
        entries.forEach((entry) => {
          if (entry.isIntersecting) {
            entry.target.classList.add('is-visible');
            observer.unobserve(entry.target);
          }
        });
      },
      { threshold: 0.12 }
    );
    reveals.forEach((el) => observer.observe(el));
  } else {
    reveals.forEach((el) => el.classList.add('is-visible'));
  }

  // Tactile cursor spotlight & subtle 3D tilt on launcher window
  const motionReduce = window.matchMedia('(prefers-reduced-motion: reduce)');
  const spotlightEls = document.querySelectorAll('.launcher-window, .feature-card');
  spotlightEls.forEach((el) => {
    el.addEventListener('pointermove', (e) => {
      const rect = el.getBoundingClientRect();
      const x = e.clientX - rect.left;
      const y = e.clientY - rect.top;
      el.style.setProperty('--mx', `${x}px`);
      el.style.setProperty('--my', `${y}px`);

      if (el.classList.contains('launcher-window') && !motionReduce.matches) {
        const rx = ((y / rect.height) - 0.5) * -3.5;
        const ry = ((x / rect.width) - 0.5) * 3.5;
        el.style.transform = `perspective(1200px) rotateX(${rx.toFixed(2)}deg) rotateY(${ry.toFixed(2)}deg)`;
      }
    });

    if (el.classList.contains('launcher-window')) {
      el.addEventListener('pointerleave', () => {
        el.style.transform = '';
      });
    }
  });

  // Full-width header curtain on scroll (zero layout jump)
  const siteHeader = document.getElementById('site-header');
  if (siteHeader) {
    const onScroll = () => {
      siteHeader.classList.toggle('is-curtain', window.scrollY > 36);
    };
    window.addEventListener('scroll', onScroll, { passive: true });
    onScroll();
  }

  applyLanguage('ru');
  void hydrateLatestRelease();
})();
