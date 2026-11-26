import React, { useState } from 'react';
import { Monitor, ShieldCheck } from 'lucide-react';
import { api, setStoredToken } from '../api';

interface AuthViewProps {
  needsSetup: boolean;
  onAuthenticated: () => void;
}

export const AuthView: React.FC<AuthViewProps> = ({ needsSetup, onAuthenticated }) => {
  const [email, setEmail] = useState('');
  const [name, setName] = useState('Amministratore');
  const [workspaceName, setWorkspaceName] = useState('WhySignage Studio');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    setBusy(true);
    try {
      const res = needsSetup
        ? await api.setup({ email, name, password, workspace_name: workspaceName })
        : await api.login({ email, password });
      setStoredToken(res.token);
      onAuthenticated();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Autenticazione fallita');
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="min-h-screen flex items-center justify-center bg-slate-950 p-4">
      <div className="w-full max-w-md rounded-2xl border border-slate-800 bg-slate-900/90 p-6 sm:p-8 shadow-2xl">
        <div className="flex items-center gap-3 mb-6">
          <div className="h-11 w-11 rounded-xl bg-indigo-600/20 border border-indigo-500/40 flex items-center justify-center text-indigo-400">
            <Monitor className="w-6 h-6" />
          </div>
          <div>
            <h1 className="text-xl font-bold text-white">WhySignage</h1>
            <p className="text-xs text-slate-400">Open-Source Multi-Zone Digital Signage</p>
          </div>
        </div>

        <h2 className="text-lg font-semibold text-slate-100 mb-1">
          {needsSetup ? 'Configurazione Iniziale Server' : 'Accedi alla Dashboard'}
        </h2>
        <p className="text-sm text-slate-400 mb-6">
          {needsSetup
            ? 'Crea il primo account Super Admin per generare e gestire la flotta schermi.'
            : 'Inserisci le tue credenziali per gestire schermi, media e layout.'}
        </p>

        {error && (
          <div className="mb-4 rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-sm text-rose-300">
            {error}
          </div>
        )}

        <form onSubmit={handleSubmit} className="space-y-4">
          {needsSetup && (
            <>
              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">
                  Nome Organizzazione
                </label>
                <input
                  type="text"
                  required
                  value={workspaceName}
                  onChange={(e) => setWorkspaceName(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">Nome</label>
                <input
                  type="text"
                  required
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
                />
              </div>
            </>
          )}

          <div>
            <label className="block text-xs font-medium text-slate-300 mb-1">Email</label>
            <input
              type="email"
              required
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="admin@azienda.it"
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
            />
          </div>

          <div>
            <label className="block text-xs font-medium text-slate-300 mb-1">Password</label>
            <input
              type="password"
              required
              minLength={8}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="Minimo 8 caratteri"
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
            />
          </div>

          <button
            type="submit"
            disabled={busy}
            className="w-full flex items-center justify-center gap-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-4 py-2.5 text-sm font-semibold text-white transition"
          >
            <ShieldCheck className="w-4 h-4" />
            {busy ? 'Attendere...' : needsSetup ? 'Inizializza Server' : 'Accedi'}
          </button>
        </form>
      </div>
    </div>
  );
};
