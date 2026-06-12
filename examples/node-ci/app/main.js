const VERSION = "1.0.0";

function greeting() {
  return "hello from likedocker CI v" + VERSION;
}

if (require.main === module) {
  console.log(greeting());
}

module.exports = { greeting, VERSION };
