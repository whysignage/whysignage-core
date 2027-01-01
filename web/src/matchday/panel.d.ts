export interface Frame {
  state: Record<string, unknown> & { rev: number };
}
export function mountPanel(
  surface: ShadowRoot,
  transport: {
    tr?: (text: string) => string;
    read?: () => Promise<Frame>;
    command?: (revision: number, command: Record<string, unknown>) => Promise<Frame>;
    logo?: (id: string) => string;
  }
): { accept: (state: Frame['state']) => void; clear: () => void; stop: () => void };
