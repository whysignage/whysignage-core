# Mobile checkout and cash desk

Payments default to off. Open Digital menu → Settings → Mobile checkout. Pick a venue and save its currency before setting up payments. Try **Test** on a dedicated test venue first. It issues no money or tax documents, but uses ordinary kitchen orders. Clear a test session in the staff receipt before changing modes. Do not mix test and production orders. A checkout can hold the price and split on that order until settlement. Paid, preparation and document status are independent.

## Staff

Open the staff QR in Settings or bookmark `/?staff=payments` over HTTPS. This link contains no credentials. Each person logs in separately through WhySignage. Use MFA, separate named accounts and separate workspaces where sites must be isolated. Scope is the entire workspace. Grant the minimum set in Roles.

| Permission | Purpose |
| --- | --- |
| menu.payments.read | Board with venue, table, time, order lines, payment and receipt state |
| menu.payments.operate | Board, payment details, cash balance, session reconciliation, receipt confirmation |
| menu.payments.refund | Add to operate to authorize refunds |
| workspace.manage | Administration including payment provider configuration and staff actions |

Require verified staff email and configure SMTP before live refunds. The operator enters an amount, confirms it, then enters an email code tied to user, order, charge, amount, currency and previous refunded total. Cash refunds record a return performed physically. The read-only board omits customer names, notes, receipt access tokens and venue QR credentials. Payment staff must still treat the board as confidential. It refreshes every ten seconds in the foreground. Filters count the 50 displayed orders. Reloading requires sign-in. The staff token lives in memory and the UI clears after five minutes idle on its next refresh. Sign out before handing over a device. Client-side lock does not revoke a stolen bearer token. Use the existing session revocation controls if a device is lost.

## Server provisioning

Use the deployment secret manager. Never enter private keys in the browser. In variable names below replace VENUE with the uppercase venue UUID with underscores instead of hyphens. Keep mappings unchanged for open orders and refunds. The UI checks presence of configuration, not account capability or network access.

* Stripe Connect direct charges require WHY_STRIPE_KEY, WHY_STRIPE_WEBHOOK, WHY_MENU_ORIGIN (canonical public HTTPS origin), and WHY_MENU_VENUE_ACCOUNT (merchant acct_ ID assigned by the operator). Onboard the merchant separately and verify ownership before binding. Use a single Stripe mode per deployment. Start with a sandbox deployment. Send connected-account checkout.session.completed, checkout.session.expired, checkout.session.async_payment_succeeded and checkout.session.async_payment_failed events to `/api/v1/public/menu-stripe`. Configure eligible methods in Stripe. The checkout uses dynamic methods and an approximately 35 minute session. The server verifies signed events and reads the session on the bound account. A browser redirect cannot mark an order paid. Check a pending session from staff before retrying. Reconcile unresolved delayed failures, off-platform refunds and disputes directly with the acquirer. Avoid taking cash while a session is still open.
* An integrated merchant gateway uses WHY_MENU_VENUE_POS_URL (HTTPS) and WHY_MENU_VENUE_POS_KEY. Select only payment methods contracted and supported by that endpoint. Wallet names in the simulator do not guarantee eligibility. Hotel room charges require customer verification by the hotel's hosted flow. Do not trust a room number supplied by the guest.
* Set fiscal handling per venue. **Manual** requires staff to issue the receipt in the local system and enter its reference. **POS** sends the document request below. **Odoo** uses the add-on below. An invoice request is a flag. Staff collect and verify the legally required customer data separately. Never put tax IDs or card data in order notes. Do not share the customer's receipt URL outside their party. Anyone holding it can view the order and participate in settlement.

### Merchant gateway v1

The endpoint receives HTTPS POST with bearer authentication and Idempotency-Key. Reject unauthorized requests. Store a durable unique result per key for money movements and documents. The sync operation must return current status. Enforce uniqueness per Charge even across cancel and pay. All values use one hundredth of the named currency internally, including JPY where prices must be whole yen. Product codes are venue menu item IDs. Map taxes and units locally. The merchant must reconcile discounts, tips, adjustments and service using local rules.

See `server/internal/api/menu_checkout_providers.go` for the versioned payload. Operations are pay, sync, cancel, refund and document. Return HTTP 2xx JSON echoing Key, Currency and Amount exactly. Payment Status is pending with an optional HTTPS URL, paid with a nonempty Reference, or failed only after final rejection or confirmed cancellation. Refund Status is refunded with Reference. For documents Amount is zero, use Total, Lines, Payments and Original to issue or adjust the receipt. Return issued with Reference and optional HTTPS URL only after local confirmation. Scope URLs to the receipt. A failure leaves a pending operation. Retry issuance from the cash desk using the same key. Never repeat the original payment.

### Odoo 19

Install `integrations/odoo/whysignage_checkout` on a server supporting custom add-ons and JSON-2. Use a dedicated API user with minimum accounting rights. Configure WHY_MENU_VENUE_ODOO_URL (HTTPS origin), WHY_MENU_VENUE_ODOO_KEY and WHY_MENU_VENUE_ODOO_DB. In Odoo set system parameters whysignage.COMPANYID.venue (venue UUID), .user (API user's numeric ID), .country (profile code). Use one binding per company. The company currency must match. Map each menu item to one Odoo product with internal reference WHY- followed by the menu item UUID. Configure WHY-SERVICE, WHY-DISCOUNT, WHY-TIP when applicable. Configure tax-inclusive prices and verify the company's fiscal localization, rounding and tax allocation before accepting orders.

The add-on prepares a draft customer invoice with a unique external key. It rejects a total mismatch. The accountant selects the customer, checks fiscal details, posts and completes required local clearance. Only then mark Fiscal receipt confirmed and refresh issuance in WhySignage. For refunds issue the credit note in accounting and record its reference manually. The connector does not reconcile bank deposits or submit documents directly to national authorities.

### Release gate

Country profiles are routing metadata, not tax engines or certifications. Enable live use only after the merchant validates the flow, timing, taxes, customer details, partial payments, proof of payment, refund and receipt requirements in the target jurisdiction. In particular a document issued only after full settlement may be unsuitable where advances need separate receipts. Validate each connected payment method, SMTP, webhook, Odoo module and POS with provider sandboxes before live activation. Contract tests use local doubles, not provider approvals.
