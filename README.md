# TV Linux Console

Самостоятельное универсальное Android TV / Google TV приложение (`com.custom.tvlinux`) с поддержкой **32-битных (`armeabi-v7a`)** и **64-битных (`arm64-v8a`)** телевизоров (включая TCL Google TV). Запускает внутри приложения сверхлёгкий **Alpine Linux 3.21** (базовый образ всего **~3 МБ**, ещё легче DietPi/Debian!) без root-прав — с **Google AI CLI (`agy`)**, **ADB**, **SSH**, **Tailscale VPN** и веб-управлением с телефона по QR-коду.

## Готовый APK (прямая ссылка)
- Последняя сборка из GitHub Releases:
  `https://github.com/Aleksandr6669/tv-linux-console/releases/download/latest/TVLinuxConsole.apk`
- Копия в репозитории: [`dist/TVLinuxConsole.apk`](dist/TVLinuxConsole.apk)
- Автосборка в **Actions → Build TV Linux Console APK**

## Возможности
- **Сверхлёгкий Alpine Linux 3.21 (~3 МБ архив)** — разворачивается в разы быстрее Debian и экономит память телевизора; пакеты ставятся через `apk add ...`.
- **Универсальный APK (`armeabi-v7a` + `arm64-v8a`)**:
  - На 64-битных ТВ (`arm64-v8a`) устанавливается официальный **Google Antigravity CLI (`agy`, `linux_arm64_musl`)**.
  - На 32-битных ТВ (`armeabi-v7a`, например TCL Smart_TV_Pro) устанавливается нативный **Google Gemini CLI** с обёрткой `agy` (и возможностью переключиться на 64-битный `agy` по SSH через `AGY_SSH_HOST=user@host`).
- **Чистый терминал на ТВ** — сразу запускает AI CLI (`agy`); по `/exit` или `Ctrl+D` открывается `bash`.
- **ADB управление ТВ** — `adb` 35.0.2 + `tv-adb` (`connect`, `pair`, `install <файл-или-url>`).
- **Tailscale + SSH** — встроенный `tailscaled` (userspace-режим без конфликта с VPN на ТВ), автоматическая совместимость с системным Android Tailscale VPN, `ssh`-клиент и `sshd`-сервер на порту `8022` (пароль по умолчанию `tvlinux`).
- **QR-код для входа в Google и телефонная веб-консоль (`http://<IP-ТВ>:7681`)** — автоопределение ссылок входа Google / Tailscale, вставка кода авторизации с телефона в одно нажатие, меню на ТВ по кнопке **`Menu` / `Info` / `F1`** или долгому нажатию **`OK`**.
