//! A bot's operations and completion checks belong to its backend. No client
//! handle or engine lock is required by the QuickJS promise queue.
use anyhow::{Result, anyhow};
use azaleajs_engine::{
    classes::ScanParams,
    ops::{self, BotCtl},
};
use serde_json::Value;

pub type Pending = Box<dyn FnMut() -> Option<Result<Value>>>;
pub enum OpResult {
    Done(Value),
    Pending(Pending),
}

pub trait Backend {
    fn call(&mut self, name: &str, args: &Value) -> Result<OpResult>;
    fn scan(&self, params: ScanParams, out: &mut Vec<i32>) -> bool;
    fn disconnect(&self);
}

impl Backend for BotCtl {
    fn call(&mut self, name: &str, args: &Value) -> Result<OpResult> {
        Ok(match ops::call(self, name, args)? {
            ops::OpResult::Done(value) => OpResult::Done(value),
            ops::OpResult::Pending(mut poll) => {
                let client = self.client.clone();
                OpResult::Pending(Box::new(move || poll(&client)))
            }
        })
    }
    fn scan(&self, params: ScanParams, out: &mut Vec<i32>) -> bool {
        ops::scan(self, params, out)
    }
    fn disconnect(&self) {
        self.client.disconnect();
    }
}

impl Backend for azaleajs_bedrock::Client {
    fn call(&mut self, name: &str, args: &Value) -> Result<OpResult> {
        if name == "goto" {
            let rx = self.goto(args)?;
            return Ok(OpResult::Pending(Box::new(move || match rx.try_recv() {
                Ok(result) => Some(result),
                Err(crossbeam_channel::TryRecvError::Empty) => None,
                Err(_) => Some(Err(anyhow!("Bedrock client disconnected"))),
            })));
        }
        azaleajs_bedrock::Client::call(self, name, args).map(OpResult::Done)
    }
    fn scan(&self, _: ScanParams, _: &mut Vec<i32>) -> bool {
        false
    }
    fn disconnect(&self) {
        self.disconnect();
    }
}
