# Nostrale

Relay Nostr privato e leggero basato su [`khatru`](https://github.com/fiatjaf/khatru) e SQLite, pensato per partire in homelab con messaggistica cifrata tra client Nostr (NIP-04 / NIP-17 / NIP-44) ed evolvere per step.

## Step 1: Relay privato per messaggistica cifrata

Funzionalità attuali:
- Whitelist di `pubkey` autorizzate (accetta sia `npub1...` che hex a 64 caratteri)
- Autenticazione **NIP-42 (`AUTH`)** opzionale/consigliata per lettura e scrittura
- Supporto ai **Gift Wrap NIP-59 / NIP-17** (`kind: 1059`) indirizzati a utenti in whitelist
- Storage persistente su **SQLite** (`/data/nostrale.db`)
- Binding solo su `127.0.0.1:3334` per esposizione sicura tramite Nginx + Cloudflare Tunnel

## Avvio rapido (Docker)

1. Crea il file `.env` partendo dall'esempio (non committarlo mai):
   ```bash
   cp .env.example .env
   ```
2. Modifica `.env` inserendo:
   - le tue `npub` autorizzate in `WHITELIST_PUBKEYS`
   - l'URL pubblico in `RELAY_URL` (es. `wss://nostr.tuodominio.tld`)
   - il token del tunnel in `CLOUDFLARE_TUNNEL_TOKEN`
3. Nella dashboard di **Cloudflare Zero Trust** (Networks → Tunnels → Public Hostname), configura il tuo dominio puntando al servizio:
   - **Type:** `HTTP`
   - **URL:** `nostrale:3334`
4. Avvia i container:
   ```bash
   docker compose up -d --build
   ```
5. Verifica lo stato locale:
   ```bash
   curl -s http://127.0.0.1:3334/healthz
   ```

## Esempio configurazione Nginx (dietro Cloudflare Tunnel)

```nginx
server {
    listen 80;
    server_name nostr.tuodominio.tld;

    location / {
        proxy_pass http://127.0.0.1:3334;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
    }
}
```
