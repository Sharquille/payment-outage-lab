'use strict';
{
  const reviews = ['"Best coffee in town."', '"It came a day early."', '"The mugs are bigger than I thought. Good."'];
  document.getElementById('review').textContent = reviews[new Date().getDate() % reviews.length];
}
