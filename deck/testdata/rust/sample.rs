//! A small cache.
#![allow(dead_code)]

use std::collections::HashMap;
use std::fmt;

/// The maximum size.
pub const MAX: usize = 64;

static mut COUNT: u32 = 0;

/* A block comment
fn not_an_item() {}
/* nested */
fn still_not_an_item() {}
*/

/// A cache.
#[derive(Debug, Clone)]
pub struct Cache<K> {
    items: HashMap<K, String>,
}

impl<K> Cache<K>
where
    K: Eq + std::hash::Hash,
{
    pub fn new() -> Self {
        Cache { items: HashMap::new() }
    }
}

impl fmt::Display for Cache<String> {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        write!(f, "cache")
    }
}

pub(crate) enum State {
    Empty,
    Full,
}

const HELP: &str = r#"usage:
fn not_an_item_either() {}
"#;

pub async fn fetch<'a>(key: &'a str) -> Option<char> {
    let c = 'x';
    Some(c)
}

macro_rules! square {
    ($x:expr) => { $x * $x };
}

extern "C" {
    fn abs(x: i32) -> i32;
}

#[cfg(test)]
mod tests {
    #[test]
    fn works() {}
}
