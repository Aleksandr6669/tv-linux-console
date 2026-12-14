# TV Assistant OS (`com.custom.tvlinux`)

Персональный голосовой AI-ассистент и консольная Linux-ОС для **Android TV / Google TV** (`armeabi-v7a` + `arm64-v8a`) на базе **минимального Debian 13 (`glibc`)**, **Google Antigravity CLI (`agy`)**, **MCP-серверов**, **ADB**, **OpenSSH** и **Tailscale VPN**.

## Готовый APK (прямая ссылка)
- Последняя сборка из GitHub Releases:
  `https://github.com/Aleksandr6669/tv-linux-console/releases/download/latest/TVLinuxConsole.apk`
- Автосборка: **Actions → Build TV Linux Console APK**

## Возможности
- **Голосовой AI-ассистент на ТВ** (как Google Assistant, но на базе Antigravity):
  - Нажатие кнопки **Микрофон / Поиск** на пульте (или кнопки `🎙` на экране) запускает нативное распознавание речи Android (`SpeechRecognizer`, `ru-RU`), отправляет задачу в `agy` (`--output-format stream-json`), показывает выполняемые инструменты в реальном времени и озвучивает ответ через `TextToSpeech`.
- **Полноценный минимальный Debian 13 (`glibc`) под капотом** (`arm64-v8a` и `armeabi-v7a`):
  - Совместимость с **MCP-серверами** (`python3`, `pip`, `venv`, `nodejs`, `npm`, `npx`), `apt-get`, `adb`, `openssh` (клиент + сервер на порту `8022`) и встроенным `tailscaled` (userspace-режим + совместимость с системным Android Tailscale).
  - На 64-битных ТВ устанавливается официальный **Google Antigravity CLI (`agy`)**; на 32-битных (`armeabi-v7a`) — нативный **Google Gemini CLI** с поддержкой MCP, **плюс** возможность указать в настройках удалённый 64-битный мозг по SSH/Tailscale (например, `root@100.82.56.122` на DietPi).
- **Управление всеми устройствами**:
  - Самим телевизором по локальному ADB (`tv-adb connect`, `tv-adb install`, запуск приложений, громкость, кнопки пульта).
  - Всеми остальными устройствами (MacBook, DietPi/Raspberry Pi, ПК, серверы) по SSH через Tailscale.
  - Любыми внешними сервисами и умным домом через **MCP-серверы** (редактор `mcpServers` JSON доступен прямо с телефона во вкладке **Система / MCP**).
- **Живая Linux-консоль и телефон-компаньон (`http://<IP-ТВ>:7681`)**:
  - В любой момент можно переключиться в полную консоль (`xterm.js`), а при первом входе в Google / Tailscale на экране ТВ автоматически появляется **QR-код**.
