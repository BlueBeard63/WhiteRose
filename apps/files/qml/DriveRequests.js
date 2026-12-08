.pragma library

// Mount/eject completions are broadcast. Only their owner may act on them.
function finish(pending, result) {
    const request = pending[result.id] ?? null;
    if (!request) return { pending: pending, request: null };
    const next = Object.assign({}, pending);
    delete next[result.id];
    return { pending: next, request: request };
}

function canOpen(request) {
    // A closed pane is null; navigating elsewhere while the mount was
    // pending cancels the old request to open it.
    return !!request?.pane && request.pane.path === request.path;
}
