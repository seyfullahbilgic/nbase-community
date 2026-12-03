"use strict";
// Presentation-only bridge. It never sends database/session data to the parent.
(async()=>{
  const response=await fetch("/__nbase/info",{cache:"no-store"});
  const info=await response.json();
  const expectedOrigin=new URL(info.platform_url).origin;
  window.addEventListener("message",(event)=>{
    if(event.source!==parent || event.origin!==expectedOrigin || event.data?.type!=="nbase-theme" || !["light","dark"].includes(event.data.theme))return;
    const theme=event.data.theme;
    document.documentElement.classList.toggle("dark",theme==="dark");
    document.documentElement.classList.toggle("light",theme==="light");
    document.documentElement.style.colorScheme=theme;
    try{localStorage.setItem("theme",theme);window.dispatchEvent(new StorageEvent("storage",{key:"theme",newValue:theme}));}catch{}
  });
})().catch(()=>{});
