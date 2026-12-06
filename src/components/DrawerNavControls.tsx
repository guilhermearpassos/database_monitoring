import React, { useEffect } from 'react';
import { css } from '@emotion/css';
import { GrafanaTheme2 } from '@grafana/data';
import { Button, Tooltip, useStyles2 } from '@grafana/ui';
import { ChevronLeft, ChevronRight } from 'lucide-react';

const getStyles = (theme: GrafanaTheme2) => ({
  group: css`
    display: inline-flex;
    align-items: center;
    gap: 4px;
  `,
  counter: css`
    font-family: ${theme.typography.fontFamilyMonospace};
    font-size: ${theme.typography.bodySmall.fontSize};
    color: ${theme.colors.text.secondary};
    padding: 0 4px;
    white-space: nowrap;
  `,
});

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) {
    return false;
  }
  const tag = target.tagName;
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable;
}

export const DrawerNavControls: React.FC<{
  currentIndex: number;
  total: number;
  onPrev: () => void;
  onNext: () => void;
  itemLabel?: string;
}> = ({ currentIndex, total, onPrev, onNext, itemLabel = 'item' }) => {
  const styles = useStyles2(getStyles);
  const canPrev = currentIndex > 0;
  const canNext = currentIndex >= 0 && currentIndex < total - 1;
  const visible = currentIndex >= 0 && total > 1;

  useEffect(() => {
    if (!visible) {
      return;
    }
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || isEditableTarget(e.target)) {
        return;
      }
      if (e.key === '[' && canPrev) {
        e.preventDefault();
        onPrev();
      } else if (e.key === ']' && canNext) {
        e.preventDefault();
        onNext();
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [visible, canPrev, canNext, onPrev, onNext]);

  if (!visible) {
    return null;
  }

  return (
    <div className={styles.group}>
      <Tooltip content={`Previous ${itemLabel} ([)`}>
        <Button
          size="sm"
          variant="secondary"
          fill="outline"
          disabled={!canPrev}
          onClick={onPrev}
          aria-label={`Previous ${itemLabel}`}
        >
          <ChevronLeft size={13} />
        </Button>
      </Tooltip>
      <span className={styles.counter}>
        {currentIndex + 1} / {total}
      </span>
      <Tooltip content={`Next ${itemLabel} (])`}>
        <Button
          size="sm"
          variant="secondary"
          fill="outline"
          disabled={!canNext}
          onClick={onNext}
          aria-label={`Next ${itemLabel}`}
        >
          <ChevronRight size={13} />
        </Button>
      </Tooltip>
    </div>
  );
};
