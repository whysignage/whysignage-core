export interface WebAuthnRegistrationJSON {
  id: string;
  rawId: string;
  type: string;
  response: {
    clientDataJSON: string;
    attestationObject: string;
    transports?: string[];
  };
}

export interface WebAuthnAssertionJSON {
  id: string;
  rawId: string;
  type: string;
  response: {
    clientDataJSON: string;
    authenticatorData: string;
    signature: string;
    userHandle?: string;
  };
}

export function isPasskeySupported(): boolean {
  return (
    typeof window !== 'undefined' &&
    typeof window.PublicKeyCredential !== 'undefined' &&
    typeof navigator !== 'undefined' &&
    typeof navigator.credentials !== 'undefined' &&
    typeof navigator.credentials.create === 'function' &&
    typeof navigator.credentials.get === 'function'
  );
}

export async function isConditionalPasskeySupported(): Promise<boolean> {
  if (!isPasskeySupported()) return false;
  const pkc = window.PublicKeyCredential as unknown as {
    getClientCapabilities?: () => Promise<{ conditionalGet?: boolean }>;
    isConditionalMediationAvailable?: () => Promise<boolean>;
  };
  try {
    if (typeof pkc.getClientCapabilities === 'function') {
      const caps = await pkc.getClientCapabilities();
      return Boolean(caps?.conditionalGet);
    }
    if (typeof pkc.isConditionalMediationAvailable === 'function') {
      return Boolean(await pkc.isConditionalMediationAvailable());
    }
  } catch {
    return false;
  }
  return false;
}

export async function signalUnknownPasskey(rpId?: string, credentialId?: string): Promise<void> {
  if (typeof window === 'undefined' || !rpId || !credentialId) return;
  const pkc = window.PublicKeyCredential as unknown as {
    signalUnknownCredential?: (opts: { rpId: string; credentialId: string }) => Promise<void>;
  };
  if (typeof pkc?.signalUnknownCredential !== 'function') return;
  try {
    await pkc.signalUnknownCredential({ rpId, credentialId });
  } catch {
    // Progressive optimization: ignore unsupported or rejected signal syncs.
  }
}

export function base64UrlToBuffer(b64u: string): ArrayBuffer {
  const clean = b64u.trim().replace(/-/g, '+').replace(/_/g, '/');
  const pad = clean.length % 4 === 0 ? '' : '='.repeat(4 - (clean.length % 4));
  const binary = atob(clean + pad);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i);
  }
  return bytes.buffer;
}

export function bufferToBase64Url(buf: ArrayBuffer | ArrayBufferView): string {
  const bytes =
    buf instanceof ArrayBuffer
      ? new Uint8Array(buf)
      : new Uint8Array(buf.buffer, buf.byteOffset, buf.byteLength);
  let binary = '';
  for (let i = 0; i < bytes.byteLength; i++) {
    binary += String.fromCharCode(bytes[i]);
  }
  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '');
}

export async function createPasskeyCredential(
  publicKeyOpts: Record<string, unknown>
): Promise<WebAuthnRegistrationJSON> {
  if (!isPasskeySupported()) {
    throw new Error('WebAuthn / Passkey non supportato su questo browser o connessione non sicura (richiesto HTTPS o localhost).');
  }

  const user = publicKeyOpts.user as { id: string; name: string; displayName: string };
  const excludeRaw = Array.isArray(publicKeyOpts.excludeCredentials)
    ? (publicKeyOpts.excludeCredentials as Array<{ id: string; type: PublicKeyCredentialType; transports?: AuthenticatorTransport[] }>)
    : [];

  const creationOptions: PublicKeyCredentialCreationOptions = {
    challenge: base64UrlToBuffer(String(publicKeyOpts.challenge || '')),
    rp: publicKeyOpts.rp as PublicKeyCredentialRpEntity,
    user: {
      id: base64UrlToBuffer(user.id),
      name: user.name,
      displayName: user.displayName,
    },
    pubKeyCredParams: publicKeyOpts.pubKeyCredParams as PublicKeyCredentialParameters[],
    timeout: typeof publicKeyOpts.timeout === 'number' ? publicKeyOpts.timeout : 60000,
    attestation: (publicKeyOpts.attestation as AttestationConveyancePreference) || 'none',
    authenticatorSelection: publicKeyOpts.authenticatorSelection as AuthenticatorSelectionCriteria | undefined,
    excludeCredentials: excludeRaw.map((c) => ({
      type: c.type || 'public-key',
      id: base64UrlToBuffer(c.id),
      transports: c.transports,
    })),
  };

  const cred = (await navigator.credentials.create({
    publicKey: creationOptions,
  })) as PublicKeyCredential | null;
  if (!cred) {
    throw new Error('Registrazione Passkey annullata.');
  }
  const resp = cred.response as AuthenticatorAttestationResponse;
  const transports =
    typeof resp.getTransports === 'function' ? resp.getTransports() : undefined;

  return {
    id: cred.id,
    rawId: bufferToBase64Url(cred.rawId),
    type: cred.type,
    response: {
      clientDataJSON: bufferToBase64Url(resp.clientDataJSON),
      attestationObject: bufferToBase64Url(resp.attestationObject),
      ...(transports && transports.length > 0 ? { transports } : {}),
    },
  };
}

export async function getPasskeyAssertion(
  publicKeyOpts: Record<string, unknown>,
  options?: { signal?: AbortSignal; mediation?: CredentialMediationRequirement }
): Promise<WebAuthnAssertionJSON> {
  if (!isPasskeySupported()) {
    throw new Error('WebAuthn / Passkey non supportato su questo browser o connessione non sicura (richiesto HTTPS o localhost).');
  }

  const pkc = window.PublicKeyCredential as unknown as {
    parseRequestOptionsFromJSON?: (json: Record<string, unknown>) => PublicKeyCredentialRequestOptions;
  };

  let requestOptions: PublicKeyCredentialRequestOptions;
  if (typeof pkc.parseRequestOptionsFromJSON === 'function') {
    requestOptions = pkc.parseRequestOptionsFromJSON(publicKeyOpts);
  } else {
    const allowRaw = Array.isArray(publicKeyOpts.allowCredentials)
      ? (publicKeyOpts.allowCredentials as Array<{ id: string; type: PublicKeyCredentialType; transports?: AuthenticatorTransport[] }>)
      : [];

    requestOptions = {
      challenge: base64UrlToBuffer(String(publicKeyOpts.challenge || '')),
      rpId: typeof publicKeyOpts.rpId === 'string' ? publicKeyOpts.rpId : undefined,
      timeout: typeof publicKeyOpts.timeout === 'number' ? publicKeyOpts.timeout : 60000,
      userVerification:
        (publicKeyOpts.userVerification as UserVerificationRequirement) || 'preferred',
      ...(allowRaw.length > 0
        ? {
            allowCredentials: allowRaw.map((c) => ({
              type: c.type || 'public-key',
              id: base64UrlToBuffer(c.id),
              transports: c.transports,
            })),
          }
        : {}),
    };
  }

  const cred = (await navigator.credentials.get({
    publicKey: requestOptions,
    ...(options?.signal ? { signal: options.signal } : {}),
    ...(options?.mediation ? { mediation: options.mediation } : {}),
  })) as PublicKeyCredential | null;
  if (!cred) {
    throw new Error('Verifica Passkey annullata.');
  }
  const resp = cred.response as AuthenticatorAssertionResponse;
  return {
    id: cred.id,
    rawId: bufferToBase64Url(cred.rawId),
    type: cred.type,
    response: {
      clientDataJSON: bufferToBase64Url(resp.clientDataJSON),
      authenticatorData: bufferToBase64Url(resp.authenticatorData),
      signature: bufferToBase64Url(resp.signature),
      ...(resp.userHandle && resp.userHandle.byteLength > 0
        ? { userHandle: bufferToBase64Url(resp.userHandle) }
        : {}),
    },
  };
}
