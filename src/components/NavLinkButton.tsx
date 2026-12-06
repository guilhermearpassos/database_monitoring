import React from 'react';
import { useHref, useNavigate } from 'react-router-dom';
import { LinkButton } from '@grafana/ui';

type BaseLinkButtonProps = React.ComponentPropsWithoutRef<typeof LinkButton>;

export interface NavLinkButtonProps extends Omit<BaseLinkButtonProps, 'href' | 'onClick'> {
  to: string;
  onClick?: React.MouseEventHandler<HTMLAnchorElement>;
  children: React.ReactNode;
}

export function buildAppHref(to: string): string {
  const bootSettings = (globalThis as { grafanaBootData?: { settings?: { appSubUrl?: string } } }).grafanaBootData
    ?.settings;
  const subUrl = (bootSettings?.appSubUrl || '').replace(/\/+$/, '');
  if (subUrl && to.startsWith('/') && !to.startsWith(`${subUrl}/`)) {
    return `${subUrl}${to}`;
  }
  return to;
}

/**
 * Renders a Grafana LinkButton (<a href=...>) so Ctrl/Cmd+click, middle-click,
 * and right-click -> "Open link in new tab" work natively, while plain left-clicks
 * use React Router SPA navigation without a full page reload.
 */
export const NavLinkButton = React.forwardRef<HTMLAnchorElement, NavLinkButtonProps>(function NavLinkButton(
  { to, onClick, target, children, ...rest },
  ref
) {
  const navigate = useNavigate();
  const routerHref = useHref(to);
  const href = buildAppHref(routerHref);

  const handleClick = (e: React.MouseEvent<HTMLAnchorElement>) => {
    onClick?.(e);
    if (
      e.defaultPrevented ||
      e.button !== 0 ||
      e.metaKey ||
      e.altKey ||
      e.ctrlKey ||
      e.shiftKey ||
      (target && target !== '_self')
    ) {
      return;
    }
    e.preventDefault();
    navigate(to);
  };

  return (
    <LinkButton
      {...rest}
      ref={ref}
      href={href}
      target={target}
      onClick={handleClick as BaseLinkButtonProps['onClick']}
    >
      {children}
    </LinkButton>
  );
});
