# Mail budgets

Persist WS_MAIL_STATE on a private local volume. By default the server uses STATE_DIRECTORY or a mailguard directory alongside the CAS. Keep the Bolt file out of web roots. Quotas apply per shared local file and do not aggregate across independent hosts. Failed storage blocks delivery. Monitor mailguard events in service logs (coalesced for five minutes).

Registration and password reset have separate rolling address limits of 1 per minute, 4 per hour and 10 per day. Protection runs before token creation. HTTP 428 carries challenge. Retry once with the numeric answer as a string within two minutes from the same source. The timing hint and honeypot supplement persistent budgets. OTP issuance has a separate 2/12/40 budget. All SMTP channels also check envelope recipients, daily volume, bursts and repeated content. Security messages remain synchronous so expired codes are never delivered by a retry queue. No credentials or message bodies are stored by these counters.
