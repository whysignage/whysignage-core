import React from 'react';
import { Lock, Sliders, Sparkles } from 'lucide-react';
import { useI18n } from '../i18n';
import type { FeatureDecision } from '../types';

export interface EasyProModeSwitchProps {
  mode: 'easy' | 'pro';
  onChange: (mode: 'easy' | 'pro') => void;
}

export const EasyProModeSwitch: React.FC<EasyProModeSwitchProps> = ({ mode, onChange }) => {
  const { t } = useI18n();
  return (
    <div
      role="group"
      aria-label={t('ops.mode.switcherLabel')}
      className="inline-flex items-center rounded-xl border border-slate-700/70 bg-slate-900/70 p-1 gap-1"
    >
      <button
        type="button"
        onClick={() => onChange('easy')}
        aria-pressed={mode === 'easy'}
        className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-semibold transition-colors ${
          mode === 'easy'
            ? 'bg-blue-600 text-white'
            : 'text-slate-300 hover:text-slate-100'
        }`}
      >
        <Sparkles className="w-3.5 h-3.5" />
        <span>{t('ops.mode.easy')}</span>
      </button>
      <button
        type="button"
        onClick={() => onChange('pro')}
        aria-pressed={mode === 'pro'}
        className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-semibold transition-colors ${
          mode === 'pro'
            ? 'bg-indigo-600 text-white'
            : 'text-slate-300 hover:text-slate-100'
        }`}
      >
        <Sliders className="w-3.5 h-3.5" />
        <span>{t('ops.mode.pro')}</span>
      </button>
    </div>
  );
};

export interface EntitlementGateBadgeProps {
  decision?: FeatureDecision;
  onSelectLocked?: (decision: FeatureDecision) => void;
}

export const EntitlementGateBadge: React.FC<EntitlementGateBadgeProps> = ({
  decision,
  onSelectLocked,
}) => {
  const { t } = useI18n();
  if (!decision || decision.allowed) {
    return null;
  }

  const label =
    decision.addon_key || decision.required_tier === 'addon'
      ? t('ops.entitlement.badgeAddon')
      : decision.required_tier === 'enterprise'
        ? t('ops.entitlement.badgeEnterprise')
        : t('ops.entitlement.badgeBusiness');

  return (
    <button
      type="button"
      onClick={() => onSelectLocked?.(decision)}
      className="inline-flex items-center gap-1 rounded-full border border-amber-500/40 bg-amber-500/10 px-2 py-0.5 text-[11px] font-semibold text-amber-400 hover:bg-amber-500/20"
      title={t('ops.entitlement.upgradeHint')}
    >
      <Lock className="w-3 h-3" />
      <span>{label}</span>
    </button>
  );
};
