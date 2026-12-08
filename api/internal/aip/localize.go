package aip

import (
	"context"
	"fmt"
	"strings"
)

// Locale is one of the languages Kura speaks.
type Locale string

const (
	LocaleEN Locale = "en"
	LocaleFR Locale = "fr"
	LocaleJA Locale = "ja"
)

// ParseAcceptLanguage picks the best supported locale from an Accept-Language
// header, honouring q-values by order of appearance. English is the fallback.
func ParseAcceptLanguage(header string) string {
	if strings.TrimSpace(header) == "" {
		return string(LocaleEN)
	}
	best := string(LocaleEN)
	bestQ := -1.0
	for _, part := range strings.Split(header, ",") {
		tag := strings.TrimSpace(part)
		q := 1.0
		if i := strings.Index(tag, ";"); i >= 0 {
			rest := strings.TrimSpace(tag[i+1:])
			tag = strings.TrimSpace(tag[:i])
			if _, err := fmt.Sscanf(rest, "q=%f", &q); err != nil {
				q = 0
			}
		}
		lang := strings.ToLower(tag)
		if i := strings.IndexAny(lang, "-_"); i >= 0 {
			lang = lang[:i]
		}
		switch lang {
		case "en", "fr", "ja":
			if q > bestQ {
				bestQ, best = q, lang
			}
		}
	}
	return best
}

// catalogue holds one message per error reason and locale. Templates take the
// same positional arguments as the *Error that raised them.
var catalogue = map[string]map[string]string{
	"ACCOUNT_NOT_FOUND": {
		"en": "Account %s was not found.",
		"fr": "Le compte %s est introuvable.",
		"ja": "口座 %s は見つかりませんでした。",
	},
	"TRANSFER_NOT_FOUND": {
		"en": "Transfer %s was not found.",
		"fr": "Le virement %s est introuvable.",
		"ja": "振替 %s は見つかりませんでした。",
	},
	"JOURNAL_NOT_FOUND": {
		"en": "Journal %s was not found.",
		"fr": "Le journal %s est introuvable.",
		"ja": "仕訳 %s は見つかりませんでした。",
	},
	"UNKNOWN_ACTION": {
		"en": "The custom method %s is not supported on this resource.",
		"fr": "La méthode personnalisée %s n'est pas prise en charge sur cette ressource.",
		"ja": "このリソースではカスタム メソッド %s はサポートされていません。",
	},
	"AMOUNT_NOT_POSITIVE": {
		"en": "The amount must be a positive number of minor units.",
		"fr": "Le montant doit être un nombre positif d'unités mineures.",
		"ja": "金額は正の最小通貨単位で指定してください。",
	},
	"INVALID_ETAG": {
		"en": "Field etag must be a positive integer; got %s.",
		"fr": "Le champ etag doit être un entier positif ; reçu %s.",
		"ja": "フィールド etag は正の整数である必要があります。受信値: %s。",
	},
	"DUPLICATE_ACCOUNT": {
		"en": "Account %s already exists.",
		"fr": "Le compte %s existe déjà.",
		"ja": "口座 %s は既に存在します。",
	},
	"ACCOUNT_FROZEN": {
		"en": "Account %s is frozen and cannot accept new entries.",
		"fr": "Le compte %s est gelé et ne peut plus recevoir d'écritures.",
		"ja": "口座 %s は凍結されているため、新しい仕訳を登録できません。",
	},
	"ACCOUNT_NOT_EMPTY": {
		"en": "Account %s still holds a non-zero balance (%s %s).",
		"fr": "Le compte %s présente encore un solde non nul (%s %s).",
		"ja": "口座 %s にはまだ残高 (%s %s) があります。",
	},
	"INSUFFICIENT_FUNDS": {
		"en": "Account %s has insufficient funds: balance %s, required %s.",
		"fr": "Fonds insuffisants sur le compte %s : solde %s, requis %s.",
		"ja": "口座 %s の残高が不足しています: 残高 %s、必要額 %s。",
	},
	"CURRENCY_MISMATCH": {
		"en": "Account %s is denominated in %s and cannot take %s entries.",
		"fr": "Le compte %s est libellé en %s et ne peut pas recevoir d'écritures en %s.",
		"ja": "口座 %s は %s 建てのため、%s の仕訳は登録できません。",
	},
	"UNKNOWN_CURRENCY": {
		"en": "Currency %s is not supported.",
		"fr": "La devise %s n'est pas prise en charge.",
		"ja": "通貨 %s は対応していません。",
	},
	"UNSUPPORTED_CURRENCY_PAIR": {
		"en": "No exchange rate is available from %s to %s.",
		"fr": "Aucun taux de change n'est disponible de %s vers %s.",
		"ja": "%s から %s への為替レートがありません。",
	},
	"AMOUNT_TOO_SMALL": {
		"en": "The amount is too small to convert without rounding to zero.",
		"fr": "Le montant est trop petit pour être converti sans être arrondi à zéro.",
		"ja": "金額が小さすぎるため、変換するとゼロに丸められます。",
	},
	"HOLD_NOT_FOUND": {
		"en": "Hold %s was not found.",
		"fr": "La réservation %s est introuvable.",
		"ja": "保留 %s は見つかりませんでした。",
	},
	"DUPLICATE_HOLD": {
		"en": "Hold %s already exists.",
		"fr": "La réservation %s existe déjà.",
		"ja": "保留 %s は既に存在します。",
	},
	"HOLD_NOT_OPEN": {
		"en": "Hold %s is %s and can no longer be captured or released.",
		"fr": "La réservation %s est %s et ne peut plus être capturée ni libérée.",
		"ja": "保留 %s は %s のため、もうキャプチャも解放もできません。",
	},
	"HOLD_EXCEEDS_BALANCE": {
		"en": "Account %s has insufficient available funds: available %s, required %s.",
		"fr": "Fonds disponibles insuffisants sur le compte %s : disponible %s, requis %s.",
		"ja": "口座 %s の利用可能残高が不足しています: 利用可能 %s、必要額 %s。",
	},
	"CAPTURE_EXCEEDS_HOLD": {
		"en": "Capture amount %s exceeds the hold amount %s.",
		"fr": "Le montant capturé %s dépasse le montant réservé %s.",
		"ja": "キャプチャ額 %s が保留額 %s を超えています。",
	},
	"TRANSFER_NOT_REFUNDABLE": {
		"en": "Transfer %s cannot be refunded.",
		"fr": "Le virement %s ne peut pas être remboursé.",
		"ja": "振替 %s は返金できません。",
	},
	"REFUND_EXCEEDS_TRANSFER": {
		"en": "Refund amount %s exceeds the refundable amount %s.",
		"fr": "Le montant du remboursement %s dépasse le montant remboursable %s.",
		"ja": "返金額 %s が返金可能額 %s を超えています。",
	},
	"UNBALANCED_JOURNAL": {
		"en": "Journal does not balance: debits %s, credits %s.",
		"fr": "Le journal n'est pas équilibré : débits %s, crédits %s.",
		"ja": "仕訳の貸借が一致していません: 借方 %s、貸方 %s。",
	},
	"WEBHOOK_ENDPOINT_NOT_FOUND": {
		"en": "Webhook endpoint %s was not found.",
		"fr": "Le point de terminaison de webhook %s est introuvable.",
		"ja": "Webhook エンドポイント %s は見つかりませんでした。",
	},
	"DUPLICATE_WEBHOOK_ENDPOINT": {
		"en": "Webhook endpoint %s already exists.",
		"fr": "Le point de terminaison de webhook %s existe déjà.",
		"ja": "Webhook エンドポイント %s は既に存在します。",
	},
	"WEBHOOK_DELIVERY_NOT_FOUND": {
		"en": "Webhook delivery %s was not found.",
		"fr": "La livraison de webhook %s est introuvable.",
		"ja": "Webhook 配信 %s は見つかりませんでした。",
	},
	"WEBHOOK_DELIVERY_NOT_DEAD": {
		"en": "Webhook delivery %s is %s and cannot be redelivered.",
		"fr": "La livraison de webhook %s est %s et ne peut pas être relivrée.",
		"ja": "Webhook 配信 %s は %s のため、再配信できません。",
	},
	"INVALID_WEBHOOK_URL": {
		"en": "The webhook URL %s is invalid; expected an absolute http or https URL.",
		"fr": "L'URL de webhook %s est invalide ; une URL http ou https absolue est attendue.",
		"ja": "Webhook URL %s が不正です。絶対 http または https URL を指定してください。",
	},
	"UNKNOWN_EVENT_TYPE": {
		"en": "Event type %s is not supported.",
		"fr": "Le type d'événement %s n'est pas pris en charge.",
		"ja": "イベントタイプ %s は対応していません。",
	},
	"OPERATION_NOT_FOUND": {
		"en": "Operation %s was not found.",
		"fr": "L'opération %s est introuvable.",
		"ja": "オペレーション %s は見つかりませんでした。",
	},
	"RECONCILIATION_NOT_FOUND": {
		"en": "Reconciliation %s was not found.",
		"fr": "Le rapprochement %s est introuvable.",
		"ja": "照合 %s は見つかりませんでした。",
	},
	"INVALID_SETTLEMENT_CSV": {
		"en": "The settlement file is invalid: %s.",
		"fr": "Le fichier de règlement est invalide : %s.",
		"ja": "決済ファイルが不正です: %s。",
	},
	"MISSING_REQUIRED_FIELD": {
		"en": "Field %s is required.",
		"fr": "Le champ %s est obligatoire.",
		"ja": "フィールド %s は必須です。",
	},
	"INVALID_FIELD_VALUE": {
		"en": "Field %s has an invalid value: %s.",
		"fr": "La valeur du champ %s est invalide : %s.",
		"ja": "フィールド %s の値が不正です: %s。",
	},
	"INVALID_FILTER": {
		"en": "The filter expression is invalid: %s.",
		"fr": "L'expression de filtre est invalide : %s.",
		"ja": "フィルタ式が不正です: %s。",
	},
	"INVALID_PAGE_TOKEN": {
		"en": "The page token is invalid or expired: %s.",
		"fr": "Le jeton de pagination est invalide ou expiré : %s.",
		"ja": "ページトークンが無効または期限切れです: %s。",
	},
	"INVALID_ARGUMENT": {
		"en": "The request is invalid: %s.",
		"fr": "La requête est invalide : %s.",
		"ja": "リクエストが不正です: %s。",
	},
	"MISSING_IDEMPOTENCY_KEY": {
		"en": "Every mutating request must carry an Idempotency-Key header.",
		"fr": "Toute requête de modification doit porter un en-tête Idempotency-Key.",
		"ja": "変更を伴うリクエストには Idempotency-Key ヘッダーが必要です。",
	},
	"IDEMPOTENCY_KEY_REUSED": {
		"en": "Idempotency-Key %s was already used with a different request payload.",
		"fr": "La clé d'idempotence %s a déjà été utilisée avec un contenu différent.",
		"ja": "冪等キー %s は異なるリクエスト内容で既に使用されています。",
	},
	"IDEMPOTENCY_IN_PROGRESS": {
		"en": "A request with Idempotency-Key %s is still in progress; retry shortly.",
		"fr": "Une requête avec la clé d'idempotence %s est en cours ; réessayez bientôt.",
		"ja": "冪等キー %s のリクエストが処理中です。しばらくして再試行してください。",
	},
	"UNAUTHENTICATED": {
		"en": "The API key is missing, unknown or revoked.",
		"fr": "La clé d'API est absente, inconnue ou révoquée.",
		"ja": "API キーが未指定か、不明または失効しています。",
	},
	"PERMISSION_DENIED": {
		"en": "The API key is not allowed to perform this operation.",
		"fr": "La clé d'API n'est pas autorisée à effectuer cette opération.",
		"ja": "この API キーには操作の権限がありません。",
	},
	"RATE_LIMITED": {
		"en": "Rate limit exceeded for this API key; retry in %s seconds.",
		"fr": "Limite de débit dépassée pour cette clé d'API ; réessayez dans %s secondes.",
		"ja": "この API キーのレート制限を超えました。%s 秒後に再試行してください。",
	},
	"INTERNAL": {
		"en": "An internal error occurred. Quote request id %s when reporting it.",
		"fr": "Une erreur interne est survenue. Indiquez l'identifiant de requête %s.",
		"ja": "内部エラーが発生しました。報告の際はリクエスト ID %s をお知らせください。",
	},
}

// render formats the localised template for reason, falling back to English
// and then to a generic message.
func render(reason, locale string, params []any) string {
	perLocale, ok := catalogue[reason]
	if !ok {
		return reason
	}
	tmpl, ok := perLocale[locale]
	if !ok {
		tmpl, ok = perLocale[string(LocaleEN)]
		if !ok {
			return reason
		}
	}
	if len(params) == 0 {
		return tmpl
	}
	return fmt.Sprintf(tmpl, params...)
}

// requestIDKey types the context key for the request id.
type requestIDKey struct{}

// WithRequestID stores the request id in ctx.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

// RequestIDFrom returns the request id stored in ctx, or "".
func RequestIDFrom(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDKey{}).(string); ok {
		return v
	}
	return ""
}
