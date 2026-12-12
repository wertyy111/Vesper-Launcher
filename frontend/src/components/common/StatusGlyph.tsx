export function StatusGlyph({
  kind = 'info',
  tooltip,
  tooltipAlign = 'left',
  role = 'status'
}: {
  kind?: 'error' | 'cloud' | 'info';
  tooltip: string;
  tooltipAlign?: 'left' | 'right' | 'center';
  role?: 'status' | 'alert';
}) {
  if (!tooltip) return null;

  return (
    <span
      className={`vesper-status-glyph is-${kind} align-${tooltipAlign}`}
      tabIndex={0}
      aria-label={tooltip}
      role={role}
    >
      {kind === 'error' ? (
        <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <path d="M10.29 3.86L1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0z" />
          <line x1="12" y1="9" x2="12" y2="13.5" />
          <line x1="12" y1="17" x2="12.01" y2="17" />
        </svg>
      ) : kind === 'cloud' ? (
        <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <path d="M17.5 19H9a5 5 0 1 1 .87-9.92A6 6 0 0 1 21 11.5a4.5 4.5 0 0 1-3.5 7.5z" />
        </svg>
      ) : (
        <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <circle cx="12" cy="12" r="9" />
          <path d="M9 12.5l2 2 4-4.5" />
        </svg>
      )}
      <span className="vesper-glyph-tooltip" role="tooltip">
        {tooltip}
      </span>
    </span>
  );
}
