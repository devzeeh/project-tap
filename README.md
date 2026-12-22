# project-tap

A backend for a **closed-loop payment card system**, written in Go. Customers, merchants and administrators each get role-protected JSON endpoints.

> [!NOTE]
> This is a backend-only project with no frontend. Use the API docs or Bruno to try it.

> [!IMPORTANT]
> This is a portfolio project and is not production-ready. Do not use real money, cards or personal data.

## Background

This was my college project for the Technopreneurship course in BS Computer Engineering (SY 2024-2025).

## Highlights

- **Layered design:** handler → service → repository, with dependencies wired in `main.go`
- **Authentication:** JWT access and refresh tokens in HttpOnly cookies or a Bearer header
- **Role-based access:** `customer`, `merchant_admin`, `merchant_staff`, `super_admin`
- **Email OTP** for signup verification and password reset
- **Integrations:** Xendit (invoices and payouts), Cloudflare R2, SMTP, Redis, MQTT
- **Server basics:** request timeouts, graceful shutdown, CORS allowlist

## Project structure

```
internal/
  auth/  admin/  merchant/  user/  payment/   # feature modules
  middleware/                                 # authentication and roles
  mqtt/                                       # MQTT service
  docs/                                       # API documentation
  pkg/                                        # cache, database, storage, responses
```

## Getting started

**Required:**

- Go 1.22+
- **Database:** stores accounts, cards and transactions
- **SMTP:** sends email, including OTP codes for signup and password reset

**Optional** (needed only for their related features):

- **Redis:** caching. The server still starts without it.
- **Object Storage:** file storage. Uploads may fail without it.
- **MQTT:** the MQTT service. The server still starts without it.
- **Payment Gateway:** invoices and payouts

```bash
git clone https://github.com/devzeeh/project-tap.git
cd project-tap
go mod download
cp .env.example .env    # then fill in your values
go run ./cmd/server     # TODO: use the folder that contains main.go
```

## Try the API

Open `http://localhost:8080/docs` while the server is running, or log in from your terminal:

```bash
curl -i -X POST http://localhost:8080/login \
  -H "Content-Type: application/json" \
  -d '{"identifier":"your-username","password":"your-password"}'
```

A successful login returns `200` and sets the `jwt` and `refresh_token` cookies. Use the access token on protected routes:

```
Authorization: Bearer <access token>
```

<div align="center">

<small>© 2025 devzeeh.</small>
<br />
<a href="#project-tap">Back to Top</a>

</div>
