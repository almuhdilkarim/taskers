# deadlock

**Forgejo overdue issue monitor with individual Telegram dispatch.**

A lightweight, zero-dependency Go command-line utility that scans open Forgejo issues, identifies items past their `due_date`, groups them by assignee, and dispatches a dedicated Telegram message per user with overdue items.

### Key Capabilities
- **Pagination-Aware API Polling:** Queries Forgejo issue and user endpoints with automatic pagination support.
- **Per-User Overdue Dispatch:** Sends separate Telegram alerts only for users with one or more overdue issues, avoiding noisy empty reports.
- **Safe Message Formatting:** Escapes HTML entities and splits long payloads cleanly across message boundaries.
- **Zero External Dependencies:** Built purely on the Go standard library for straightforward single-binary deployment and scheduled execution (e.g., `systemd` timers or `cron`).


Berikut panduan lengkap untuk menjalankan **deadlock** mulai dari persiapan kredensial, pengujian lokal, hingga instalasi dan penjadwalan otomatis menggunakan `systemd` pada Arch Linux.

---

### 1. Persiapan Token Forgejo & Bot Telegram

1. **Buat Personal Access Token (PAT) di Forgejo:**
* Masuk ke akun Forgejo Anda, lalu buka **Settings > Applications > Generate New Token**.
* Berikan izin baca (*Read*) pada scope **`issue`** dan **`user`** (agar dapat membaca daftar user dan issue).
* Salin token yang dihasilkan.


2. **Siapkan Bot Telegram & Chat ID:**
* Buat bot baru melalui `@BotFather` di Telegram dan simpan **`TG_BOT_TOKEN`**.
* Tambahkan bot tersebut ke grup tujuan (atau mulai percakapan langsung jika ingin dikirim ke chat pribadi).
* Dapatkan **`TG_CHAT_ID`** grup atau akun Anda (misalnya melalui `@userinfobot` atau endpoint `[https://api.telegram.org/bot](https://api.telegram.org/bot)<TOKEN>/getUpdates`).



---

### 2. Pengujian Lokal (Sebelum Instalasi Sistem)

1. **Siapkan File Konfigurasi Uji (`packer/test.conf`):**
```bash
cp packer/config.conf.example packer/test.conf
chmod 600 packer/test.conf

```


Edit `packer/test.conf` dengan kredensial uji Anda:
```ini
FORGEJO_URL=https://git.domainanda.com
FORGEJO_TOKEN=masukkan_token_forgejo_anda
TG_BOT_TOKEN=masukkan_token_bot_telegram
TG_CHAT_ID=-1001234567890
TIMEZONE=Asia/Jakarta

```


2. **Jalankan Skrip Testing:**
Pastikan `defaultConfigPath` di `source/main.go` menggunakan `var` (`var defaultConfigPath = "/etc/deadlock/config.conf"`), lalu jalankan:
```bash
chmod +x scripts/test-deadlock.sh
./scripts/test-deadlock.sh

```


Jika terdapat user dengan issue yang melewati `due_date`, bot Telegram akan mengirim 1 pesan per user ke `TG_CHAT_ID`.

---

### 3. Build & Instalasi Paket Arch Linux (`makepkg`)

1. **Build Paket dari Root Repository:**
```bash
makepkg -f

```


2. **Instal Paket dengan `pacman`:**
```bash
sudo pacman -U deadlock-*.pkg.tar.*

```


Perintah ini akan memasang:
* Binary utama: `/usr/bin/deadlock`
* Konfigurasi: `/etc/deadlock/config.conf` dan `/etc/deadlock/config.conf.example`
* Unit `systemd`: `/usr/lib/systemd/system/deadlock.service` dan `/usr/lib/systemd/system/deadlock.timer`



---

### 4. Konfigurasi Produksi

1. **Isi Konfigurasi Produksi:**
```bash
sudo nano /etc/deadlock/config.conf

```


Masukkan `FORGEJO_URL`, `FORGEJO_TOKEN`, `TG_BOT_TOKEN`, `TG_CHAT_ID`, dan `TIMEZONE`.
2. **Pastikan Permission Aman:**
```bash
sudo chown -R root:root /etc/deadlock
sudo chmod 750 /etc/deadlock
sudo chmod 640 /etc/deadlock/config.conf

```



---

### 5. Menjalankan & Mengaktifkan Jadwal Otomatis (`systemd`)

1. **Uji Eksekusi Manual Service:**
```bash
sudo systemctl start deadlock.service

```


2. **Periksa Log Eksekusi:**
```bash
sudo journalctl -u deadlock.service -n 30 --no-pager

```


Jika tidak ada pesan `[ERROR]`, eksekusi berjalan normal.
3. **Aktifkan Penjadwalan Otomatis (`deadlock.timer`):**
```bash
sudo systemctl enable --now deadlock.timer

```


4. **Verifikasi Jadwal Aktif:**
```bash
systemctl list-timers deadlock.timer --no-pager

```


Secara default (sesuai `packer/deadlock.timer`), aplikasi akan berjalan otomatis setiap hari Senin–Jumat pukul `08:30:00`. Untuk mengubah jadwal, edit `OnCalendar` di `/usr/lib/systemd/system/deadlock.timer` (atau buat *drop-in override* via `sudo systemctl edit deadlock.timer`), lalu jalankan `sudo systemctl daemon-reload`.

---

### 6. Pembaruan Aplikasi (*Upgrade*)

Saat ada perubahan kode di `source/`:

1. Naikkan `pkgver` atau `pkgrel` di `PKGBUILD`.
2. Jalankan ulang `makepkg -f && sudo pacman -U deadlock-*.pkg.tar.*`.
3. File `/etc/deadlock/config.conf` Anda tidak akan tertimpa karena sudah terdaftar di `backup=('etc/deadlock/config.conf')`.