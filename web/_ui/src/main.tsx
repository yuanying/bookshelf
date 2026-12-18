import { render } from 'preact';

const root = document.getElementById('app');
if (root) {
  render(<h1>本棚</h1>, root);
}
