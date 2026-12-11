  function reinitBootWidgets() {
    initArchPanZoom();
    initCodeCopyButtons();
    initNotificationCenter();
  }

  document.addEventListener("htmx:afterSwap", reinitBootWidgets);
  document.addEventListener("htmx:historyRestore", reinitBootWidgets);
  initTooltips();
  initCodeCopyButtons();
  initArchPanZoom();
  initDocTabs();
  initTocScrollspy();
  initThreadComposer();
  initInlineAnnotations();
  initActionDock();
  initDecisionReceiptFocus();
  initNotificationCenter();
})();
