// "Run update" on the home page: shows which files an update rewrites and which it keeps.
(function () {
  const tree = document.querySelector('[data-tree]');
  const button = tree.querySelector('button');
  const status = tree.querySelector('[role="status"]');
  const before = status.textContent;
  let updated = false;

  button.hidden = false;
  button.addEventListener('click', () => {
    updated = !updated;
    tree.classList.toggle('is-updated', updated);
    tree.querySelectorAll('[data-owner]').forEach((el) => {
      el.textContent = updated ? el.dataset.after : el.dataset.owner;
    });
    status.textContent = updated ? 'The update rewrote the generated files and kept yours.' : before;
    button.textContent = updated ? 'Start again' : 'Run update';
  });
})();
