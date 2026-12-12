# Vesper Launcher

<p align="center">
  <a href="https://github.com/wertyy111/Vesper-Launcher/releases/latest">
    <img src="https://img.shields.io/github/v/release/wertyy111/Vesper-Launcher?style=flat-square&label=Release&color=5a8f69" alt="Latest Release" />
  </a>
  <a href="https://github.com/wertyy111/Vesper-Launcher/actions/workflows/ci.yml">
    <img src="https://img.shields.io/github/actions/workflow/status/wertyy111/Vesper-Launcher/ci.yml?style=flat-square&label=CI" alt="CI Status" />
  </a>
  <a href="https://github.com/wertyy111/Vesper-Launcher/actions/workflows/release.yml">
    <img src="https://img.shields.io/github/actions/workflow/status/wertyy111/Vesper-Launcher/release.yml?style=flat-square&label=Release%20Build" alt="Release Build" />
  </a>
  <a href="./LICENSE">
    <img src="https://img.shields.io/badge/License-MIT-blue?style=flat-square" alt="MIT License" />
  </a>
</p>

> Лёгкий кроссплатформенный Minecraft-лаунчер на **Go + Wails v2 + React 18** с интерфейсом **Liquid Glass**, встроенным конструктором сборок, каталогом Modrinth/CurseForge, облачными аккаунтами и автоматическими обновлениями.

<p align="center">
  <img src="docs/screenshots/launcher-main.png" alt="Vesper Launcher — Главный экран" width="900" />
</p>

---

## Скачать (v1.0.68)

Все актуальные сборки, установщики и `manifest.json` доступны на странице [Releases](https://github.com/wertyy111/Vesper-Launcher/releases/latest) и на сайте [wertyy111.github.io/Vesper-Launcher](https://wertyy111.github.io/Vesper-Launcher/) (зеркало: [vesper-launcher.pages.dev](https://vesper-launcher.pages.dev)):

| Платформа | Прямая загрузка | Архив / Установщик |
| :--- | :--- | :--- |
| **Windows (x64)** | [VesperLauncher-windows-amd64.exe](https://github.com/wertyy111/Vesper-Launcher/releases/latest/download/VesperLauncher-windows-amd64.exe) | [VesperLauncher-windows-amd64.zip](https://github.com/wertyy111/Vesper-Launcher/releases/latest/download/VesperLauncher-windows-amd64.zip) |
| **macOS (Apple Silicon)** | [VesperLauncher-darwin-arm64.dmg](https://github.com/wertyy111/Vesper-Launcher/releases/latest/download/VesperLauncher-darwin-arm64.dmg) | [VesperLauncher-darwin-arm64.zip](https://github.com/wertyy111/Vesper-Launcher/releases/latest/download/VesperLauncher-darwin-arm64.zip) |
| **macOS (Intel)** | [VesperLauncher-darwin-amd64.dmg](https://github.com/wertyy111/Vesper-Launcher/releases/latest/download/VesperLauncher-darwin-amd64.dmg) | [VesperLauncher-darwin-amd64.zip](https://github.com/wertyy111/Vesper-Launcher/releases/latest/download/VesperLauncher-darwin-amd64.zip) |
| **Linux (x64)** | [VesperLauncher-linux-amd64](https://github.com/wertyy111/Vesper-Launcher/releases/latest/download/VesperLauncher-linux-amd64) | [vesper-launcher_1.0.68_amd64.deb](https://github.com/wertyy111/Vesper-Launcher/releases/latest/download/vesper-launcher_1.0.68_amd64.deb) · [.tar.gz](https://github.com/wertyy111/Vesper-Launcher/releases/latest/download/VesperLauncher-linux-amd64.tar.gz) |

---

## Возможности

- **Интерфейс Liquid Glass**: полупрозрачное стекло с нативным размытием фона (включая Wayland `ext_background_effect_v1` и Hyprland), адаптивные арты под выбранную версию Minecraft и минималистичная навигация.
- **Все загрузчики из коробки**: Vanilla, Fabric, Forge, NeoForge, OptiFine (включая встроенный патчер для `1.16.5`) + автоматический подбор Java (8, 16, 17, 21).
- **Конструктор сборок и менеджер контента**:
  - Создание собственных сборок с нуля с проверкой зависимостей и совместимости модов через Modrinth.
  - Включение, отключение и удаление **модов**, **ресурспаков** и **шейдеров** прямо с главного экрана.
  - Каталог Modrinth / CurseForge с бесконечной подгрузкой, галереей скриншотов и автопереводом описаний.
- **Кроссплатформенное автообновление при запуске**:
  - Проверка `manifest.json` и GitHub Releases перед открытием окна.
  - Скачивание во временный файл с проверкой **SHA-256**, атомарная замена бинарника/архива (`.exe` с `.old`-бэкапом и откатом на Windows, `.app`-бандл на macOS, бинарник/`.tar.gz` на Linux) и автоматический перезапуск.
- **Аккаунты, скины и друзья**: облачные аккаунты Vesper (Cloudflare Workers + D1), система друзей, загрузка и синхронизация скинов (`authlib-injector`), Microsoft OAuth, Ely.by и офлайн-режим.

---

## Архитектура репозитория

```text
├── cmd/
│   ├── vesper-update-server/      # Сервер раздачи обновлений и манифестов
│   ├── vesper-updater-cli/        # CLI-утилита проверки и загрузки обновлений
│   └── vesper-release-publisher/  # Генератор manifest.json с SHA-256 для релизов
├── pkg/updater/                   # Кроссплатформенная библиотека обновлений (SemVer, SHA-256, zip/tar.gz/.app)
├── internal/
│   ├── bridge/                    # Wails-мост между Go-бэкендом и React UI, менеджер сборок
│   ├── minecraft/                 # Загрузка версий, аргументы запуска, Fabric/Forge/NeoForge/OptiFine
│   ├── mods/                      # Клиенты Modrinth / CurseForge и проверка совместимости
│   ├── java/                      # Детекция и установка Java
│   ├── account/ & auth/ & skins/  # Аккаунты Vesper, Microsoft OAuth, Ely.by, скины
│   ├── updater/                   # Сервис автообновления лаунчера
│   └── verification/              # Интеграционная матрица тестов
├── frontend/                      # React 18 + TypeScript + Vite
├── backend/vesper-account-api/    # Cloudflare Worker + D1 для аккаунтов, друзей и телеметрии
├── docs/screenshots/              # Скриншоты интерфейса
└── .github/workflows/             # CI и кроссплатформенный релизный пайплайн
```

---

## Сборка и тестирование

### Требования
- **Go 1.23+**
- **Node.js 20+**
- **Wails CLI v2** (`go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.0`)
- На Linux: `libgtk-3-dev` и `libwebkit2gtk-4.1-dev`

### Локальная сборка
```bash
cd frontend && npm ci && npm run build && cd ..
wails build -tags webkit2_41
./build/bin/VesperLauncher
```

### Запуск тестов
```bash
go test -tags webkit2_41 ./...
```

---

## Лицензия

Проект распространяется под лицензией [MIT License](./LICENSE).
© Исторический архив C#-версии сохранён в [`csharp-legacy-source.zip`](./csharp-legacy-source.zip).
