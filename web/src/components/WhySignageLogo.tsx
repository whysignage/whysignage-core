import React, { useEffect, useState } from 'react';
import { useTheme } from '../theme';

export interface WhySignageLogoProps {
  variant?: 'icon' | 'full';
  customLogoUrl?: string;
  themeOverride?: 'light' | 'dark';
  alt?: string;
  className?: string;
  style?: React.CSSProperties;
}

export const WhySignageLogo: React.FC<WhySignageLogoProps> = ({
  variant = 'icon',
  customLogoUrl,
  themeOverride,
  alt = 'WhySignage',
  className = '',
  style,
}) => {
  const { resolvedTheme } = useTheme();
  const [customFailed, setCustomFailed] = useState(false);

  useEffect(() => {
    setCustomFailed(false);
  }, [customLogoUrl]);

  const activeTheme = themeOverride || resolvedTheme;
  const builtInSrc =
    variant === 'full'
      ? activeTheme === 'light'
        ? '/brand/whysignage-logo-light.svg'
        : '/brand/whysignage-logo-dark.svg'
      : activeTheme === 'light'
      ? '/brand/whysignage-icon-light.svg'
      : '/brand/whysignage-icon-dark.svg';

  const trimmedCustom = (customLogoUrl || '').trim();
  const src = trimmedCustom && !customFailed ? trimmedCustom : builtInSrc;

  return (
    <img
      src={src}
      alt={alt}
      onError={() => {
        if (trimmedCustom && !customFailed) setCustomFailed(true);
      }}
      className={`object-contain select-none ${className}`}
      style={style}
    />
  );
};
