import {x,y,smooth,inland,bay,start as routeStart,end as routeEnd} from './route.mjs'
import {tangent} from './drive.mjs'

// Keep wheel rotation unwrapped. At race speeds it can turn more than
// a full revolution between two samples.
const continuous=['s','offset','heading','speed','steer','roll','pitch','lean','rpm','load']
export function recording(initial){
  const frames=[{...initial}]
  let next=1
  function capture(car){
    if(car.time<next/30)return
    frames.push({...car})
    next++
  }
  function review(last){
    const samples=frames.slice()
    if(last.time>samples.at(-1).time)samples.push({...last})
    function sample(time){
      let lo=0,hi=samples.length-1
      while(hi-lo>1){
        const mid=(lo+hi)>>1
        if(samples[mid].time<=time)lo=mid
        else hi=mid
      }
      const a=samples[lo],b=samples[hi]
      if(time>=b.time)return {...b}
      const f=(time-a.time)/(b.time-a.time)
      const car={...a,time}
      for(const key of continuous)car[key]+=f*(b[key]-a[key])
      return car
    }
    return {sample,duration:last.time,shots:cut(samples)}
  }
  return {capture,review}
}

const rollingSequence=['侧前领航','车内']

function findSampleIndex(samples,goal){
  let lo=0,hi=samples.length-1
  while(hi-lo>1){
    const mid=(lo+hi)>>1
    if(samples[mid].time<=goal)lo=mid
    else hi=mid
  }
  return hi
}

function framePos(fr){
  return [x(fr.s)+fr.offset,y(fr.s),-fr.s]
}

function clamp(v,lo,hi){
  return Math.max(lo,Math.min(hi,v))
}

function pointInFixedFrustum(camPos,look,vfovDeg,aspect,pt){
  let fx=look[0]-camPos[0],fy=look[1]-camPos[1],fz=look[2]-camPos[2]
  const fl=Math.hypot(fx,fy,fz)
  if(fl<1e-6)return false
  fx/=fl;fy/=fl;fz/=fl
  let rx=-fz,ry=0,rz=fx
  const rl=Math.hypot(rx,rz)
  if(rl<1e-6)return false
  rx/=rl;rz/=rl
  const ux=ry*fz-rz*fy,uy=rz*fx-rx*fz,uz=rx*fy-ry*fx
  const dx=pt[0]-camPos[0],dy=(pt[1]+.45)-camPos[1],dz=pt[2]-camPos[2]
  const depth=dx*fx+dy*fy+dz*fz
  if(depth<=.15)return false
  const tanV=Math.tan(vfovDeg*Math.PI/360)
  const tanH=tanV*aspect
  const nx=Math.abs((dx*rx+dy*ry+dz*rz)/(depth*tanH))
  const ny=Math.abs((dx*ux+dy*uy+dz*uz)/(depth*tanV))
  return nx<=1&&ny<=1
}

function roadHeadingAt(s){
  return Math.atan2(x(s+1.5)-x(s-1.5),3.0)
}

function sBendInfo(s){
  if((s>-2325&&s<-1995)||(s>260&&s<580))return null
  const h0=roadHeadingAt(s-170),h1=roadHeadingAt(s-78),h2=roadHeadingAt(s+14)
  const turn1=h1-h0,turn2=h2-h1
  if(turn1*turn2<0&&Math.abs(turn1)>=.14&&Math.abs(turn2)>=.14&&Math.abs(turn1-turn2)>=.38){
    return turn2>0?-1:1
  }
  return null
}

function approxGroundRelY(s,lat){
  const land=inland(s)
  const field=smooth(1160,1260,s)-smooth(1860,1960,s)
  const hill=land*(1-field)
  if(lat>=-5.2&&lat<=4.85)return 0
  if(lat>4.85&&lat<=5.55&&bay(s)<.98&&land<.6)return .78
  if(lat>5.55){
    if(hill<.05)return -.2
    return hill*(.6+Math.max(0,lat-10)*.55)
  }
  return Math.max(0,(-lat-6.5)*1.45)
}

function hasClearSightline(camPos,carPos){
  const tx=carPos[0],ty=carPos[1]+.55,tz=carPos[2]
  for(let step=0;step<=7;step++){
    const u=step/8
    const px=camPos[0]+(tx-camPos[0])*u
    const py=camPos[1]+(ty-camPos[1])*u
    const pz=camPos[2]+(tz-camPos[2])*u
    const su=-pz
    const lat=px-x(su),h=py-y(su)
    const minClear=step===0?.65:.20
    if(h<approxGroundRelY(su,lat)+minClear)return false
    if(su>-2315&&su<-2005){
      if(Math.abs(lat)>4.50||h>4.10)return false
    }else if(su>300&&su<550){
      if(lat<-7.5)return false
    }else if(su<=-2450){
      if(Math.abs(lat)>6.6)return false
    }else if(lat<-5.35&&!(su>1180&&su<1920)){
      return false
    }
  }
  return true
}

function evalFixedAimAndFOV(sh,fr,camPos){
  if(!sh.pan)return {look:sh.fixed.look,fov:sh.fixed.fov}
  const p=framePos(fr)
  const rng=Math.hypot(camPos[0]-p[0],camPos[1]-p[1],camPos[2]-p[2])
  const panIn=smooth(sh.pan.holdEnd,sh.pan.holdEnd+1.10,fr.time)
  const stopLock=smooth(sh.pan.stopTime-.25,sh.pan.stopTime+.10,fr.time)
  const carAim=[p[0],p[1]+.68,p[2]]
  const live=[
    carAim[0]+(sh.pan.stopAim[0]-carAim[0])*stopLock,
    carAim[1]+(sh.pan.stopAim[1]-carAim[1])*stopLock,
    carAim[2]+(sh.pan.stopAim[2]-carAim[2])*stopLock
  ]
  const look=[
    sh.pan.holdAim[0]+(live[0]-sh.pan.holdAim[0])*panIn,
    sh.pan.holdAim[1]+(live[1]-sh.pan.holdAim[1])*panIn,
    sh.pan.holdAim[2]+(live[2]-sh.pan.holdAim[2])*panIn
  ]
  const liveFOV=clamp(17+135/(rng+5),22,33)*(1-stopLock)+sh.pan.stopFOV*stopLock
  const fov=sh.pan.holdFOV*(1-panIn)+liveFOV*panIn
  return {look,fov}
}

function measureFixedPass(samples,sh,camPos,startT,minPre,maxPre,minOnScreen,postHold){
  const endAll=samples.at(-1).time
  const aspect=16/9
  const maxProbe=Math.min(endAll,startT+8.2)
  let firstIn=-1,lastIn=-1,exited=false
  for(let t=startT;t<=maxProbe;t+=.06){
    const fr=samples[findSampleIndex(samples,t)]
    const {look,fov}=evalFixedAimAndFOV(sh,fr,camPos)
    const inFrame=pointInFixedFrustum(camPos,look,fov,aspect,framePos(fr))
    if(inFrame){
      if(firstIn<0){
        firstIn=t
        if(firstIn-startT<minPre||firstIn-startT>maxPre)return null
      }else if(exited&&t-lastIn>.25){
        return null
      }
      lastIn=t
      exited=false
    }else if(firstIn>=0){
      exited=true
      if(t-lastIn>=postHold)break
    }
  }
  if(firstIn<0||!exited||lastIn-firstIn<minOnScreen)return null
  const endT=lastIn+postHold
  if(endT>endAll-.3)return null
  for(const probe of [firstIn+.18,(firstIn+lastIn)*.5,lastIn-.18]){
    const fr=samples[findSampleIndex(samples,probe)]
    if(!hasClearSightline(camPos,framePos(fr)))return null
  }
  return endT
}

function buildSBendPanShot(samples,startT){
  const endAll=samples.at(-1).time
  if(startT<7.0||startT+6.2>endAll)return null
  const postHold=1.95
  for(let dt=3.7;dt<=4.7;dt+=.25){
    const passIdx=findSampleIndex(samples,startT+dt)
    if(passIdx>=samples.length-4)break
    const pass=samples[passIdx]
    if(pass.speed<10||pass.s>=routeEnd-40)continue
    const outSide=sBendInfo(pass.s)
    if(outSide==null)continue
    for(const sideSign of [outSide,-outSide]){
      const lat=sideSign*4.42,h=sideSign<0?1.65:1.25
      const camPos=[x(pass.s)+lat,y(pass.s)+h,-pass.s]
      const appearT=startT+1.95
      const appearP=framePos(samples[findSampleIndex(samples,appearT)])
      const holdFOV=15
      const stopT=pass.time-.28
      const stopP=framePos(samples[findSampleIndex(samples,stopT)])
      const stopAim=[stopP[0],stopP[1]+.68,stopP[2]]
      const stopRng=Math.hypot(camPos[0]-stopP[0],camPos[1]-stopP[1],camPos[2]-stopP[2])
      const stopFOV=clamp(17+135/(stopRng+5),22,32)
      for(const shift of [-11,11,-15.5,15.5,-20.5,20.5]){
        const holdAim=[appearP[0]+shift,appearP[1]+.68,appearP[2]]
        const shot={
          start:startT,name:'S弯摇摄',tripod:[pass.s,lat,h],
          pan:{holdAim,holdEnd:appearT,holdFOV,stopTime:stopT,stopAim,stopFOV}
        }
        const endT=measureFixedPass(samples,shot,camPos,startT,1.50,2.40,1.40,postHold)
        if(endT!=null)return {shot,endT}
      }
    }
  }
  return null
}

function buildThreeActFixed(samples,startT,kind,sideSign){
  const endAll=samples.at(-1).time
  if(startT+5.4>endAll)return null
  const postHold=1.95

  if(kind===0){
    for(const dt of [3.95,4.35,3.60]){
      const pass=samples[findSampleIndex(samples,startT+dt)]
      const s=pass.s
      if(pass.time-startT<3.2||s>=routeEnd-15)continue
      const inGallery=s>-2315&&s<-2005
      let useSide=s>295&&s<550&&sideSign<0?1:sideSign
      const lat=useSide*(inGallery?3.95:4.25)
      const h=useSide<0&&!inGallery?1.55:1.08
      const camPos=[x(s)+lat,y(s)+h,-s]
      const enterP=framePos(samples[findSampleIndex(samples,startT+1.95)])
      const nearP=framePos(samples[findSampleIndex(samples,pass.time-.55)])
      const midP=[enterP[0]+(nearP[0]-enterP[0])*.55,enterP[1]+(nearP[1]-enterP[1])*.55,enterP[2]+(nearP[2]-enterP[2])*.55]
      const cands=[
        [[midP[0]-useSide*3.0,midP[1]+.55,midP[2]],26],
        [[midP[0]+useSide*3.0,midP[1]+.55,midP[2]],26],
        [[nearP[0]-useSide*2.2,nearP[1]-.05,nearP[2]],24],
        [[midP[0]-useSide*5.2,midP[1]+.55,midP[2]],27],
        [[midP[0]+useSide*5.2,midP[1]+.55,midP[2]],27],
        [[midP[0]-useSide*7.5,midP[1]+.55,midP[2]],28]
      ]
      for(const [look,fov] of cands){
        const shot={start:startT,name:'正面迎头',tripod:[s,lat,h],fixed:{look,fov}}
        const endT=measureFixedPass(samples,shot,camPos,startT,1.55,2.40,1.30,postHold)
        if(endT!=null)return {shot,endT}
      }
    }
  }else if(kind===1){
    for(const dt of [2.35,2.75,3.15,3.55]){
      const pass=samples[findSampleIndex(samples,startT+dt)]
      const s=pass.s
      if((s>-2315&&s<-2005)||s>=routeEnd-15)continue
      const inMeadow=s>1180&&s<1920,inAlpine=s<=-2450
      const land=inland(s),field=smooth(1160,1260,s)-smooth(1860,1960,s),hill=land*(1-field)
      let useSide=sideSign,lat,h,fov,backShift
      if(inAlpine){lat=useSide*6.1;h=1.85;fov=44;backShift=9.5}
      else if(inMeadow){lat=useSide*27.5;h=3.80;fov=38;backShift=3.0}
      else if(hill>.15){useSide=1;lat=16.5;h=5.60;fov=42;backShift=5.0}
      else{useSide=1;lat=28.5;h=4.30;fov=38;backShift=3.0}
      const camPos=[x(s)+lat,y(s)+h,-s]
      const lookS=s-backShift
      const look=[x(lookS)-useSide*2.5,y(lookS)+.85,-lookS]
      const shot={start:startT,name:'侧面长镜',tripod:[s,lat,h],fixed:{look,fov}}
      const endT=measureFixedPass(samples,shot,camPos,startT,1.55,2.40,.95,postHold)
      if(endT!=null)return {shot,endT}
    }
  }else if(kind===2){
    for(const dt of [3.15,3.55,3.95,4.35]){
      const pass=samples[findSampleIndex(samples,startT+dt)]
      const s=pass.s
      if(s>=routeEnd-15)continue
      const inGallery=s>-2315&&s<-2005,inAlpine=s<=-2450,inMeadow=s>1180&&s<1920
      let useSide=sideSign,lat,h
      if(inGallery){lat=useSide*4.05;h=1.38}
      else if(inAlpine){lat=useSide*5.6;h=1.75}
      else if(inMeadow){lat=useSide*9.4;h=2.10}
      else{useSide=1;lat=9.6;h=2.40}
      const camPos=[x(s)+lat,y(s)+h,-s]
      const lookS=s-22
      for(const crossBias of [-useSide*3.2,-useSide*6.5,useSide*2.5,-useSide*9.5]){
        const look=[x(lookS)+crossBias,y(lookS)+.72,-lookS]
        const shot={start:startT,name:'斜前定机',tripod:[s,lat,h],fixed:{look,fov:31}}
        const endT=measureFixedPass(samples,shot,camPos,startT,1.55,2.40,1.25,postHold)
        if(endT!=null)return {shot,endT}
      }
    }
  }else if(kind===3){
    const pass=samples[findSampleIndex(samples,startT+1.95)]
    const s=pass.s
    if(startT+6.2>endAll||s>=routeEnd-65)return null
    const inGallery=s>-2315&&s<-2005
    const useSide=s>295&&s<550&&sideSign<0?1:sideSign
    const lat=useSide*4.35,h=!inGallery&&useSide>0?2.25:1.75
    const camPos=[x(s)+lat,y(s)+h,-s]
    const lookS=Math.min(routeEnd+35,s+(inGallery?28:44))
    let biasX=-lat*.25
    if(s>-220&&s<90)biasX+=5.5
    else if(s>3180&&s<3320)biasX+=4.5
    const look=[x(lookS)+biasX,y(lookS)+1.05,-lookS]
    const shot={start:startT,name:'海岸远景',tripod:[s,lat,h],fixed:{look,fov:36}}
    const endT=measureFixedPass(samples,shot,camPos,startT,1.55,2.35,1.60,postHold)
    if(endT!=null)return {shot,endT}
    const earlyP=framePos(samples[findSampleIndex(samples,startT+1.15)])
    const afterP=framePos(samples[findSampleIndex(samples,pass.time+.55)])
    const farP=framePos(samples[findSampleIndex(samples,startT+4.2)])
    if(!pointInFixedFrustum(camPos,look,36,16/9,earlyP)&&pointInFixedFrustum(camPos,look,36,16/9,afterP)&&
      hasClearSightline(camPos,afterP)&&hasClearSightline(camPos,farP)){
      return {shot,endT:Math.min(endAll,startT+6.2)}
    }
  }else if(kind===4){
    for(const dt of [3.90,4.30,3.55]){
      const pass=samples[findSampleIndex(samples,startT+dt)]
      const s=pass.s
      if(pass.time-startT<3.2||s>=routeEnd-20)continue
      const inGallery=s>-2315&&s<-2005,inAlpine=s<=-2450,inMeadow=s>1180&&s<1920
      let useSide=sideSign,lat,h
      if(inGallery){lat=useSide*4.05;h=1.35}
      else if(inAlpine){lat=useSide*5.5;h=1.75}
      else if(inMeadow){lat=useSide*7.5;h=1.95}
      else{useSide=1;lat=7.8;h=2.15}
      const camPos=[x(s)+lat,y(s)+h,-s]
      const appearT=startT+1.90
      const appearP=framePos(samples[findSampleIndex(samples,appearT)])
      const holdFOV=16
      const stopT=pass.time-.25
      const stopP=framePos(samples[findSampleIndex(samples,stopT)])
      const stopAim=[stopP[0],stopP[1]+.68,stopP[2]]
      const stopRng=Math.hypot(camPos[0]-stopP[0],camPos[1]-stopP[1],camPos[2]-stopP[2])
      const stopFOV=clamp(18+130/(stopRng+5),23,33)
      for(const shift of [-11.5,11.5,-16,16,-21.5,21.5]){
        const holdAim=[appearP[0]+shift,appearP[1]+.68,appearP[2]]
        const shot={
          start:startT,name:'路侧摇摄',tripod:[s,lat,h],
          pan:{holdAim,holdEnd:appearT,holdFOV,stopTime:stopT,stopAim,stopFOV}
        }
        const endT=measureFixedPass(samples,shot,camPos,startT,1.55,2.40,1.45,postHold)
        if(endT!=null)return {shot,endT}
      }
    }
  }
  return null
}

function cut(samples){
  if(!samples.length)return [{start:0,name:'追随'}]
  const shots=[]
  const endAll=samples.at(-1).time
  let cursor=0,rollingIdx=0,fixedRun=0,lastName='',sideToggle=-1,lastSBendEnd=-25,lastVistaEnd=-30

  function addRolling(dur){
    const until=Math.min(endAll,cursor+dur)
    if(until-cursor<1.2)return
    let name=rollingSequence[rollingIdx++%rollingSequence.length]
    if(name===lastName)name=rollingSequence[rollingIdx++%rollingSequence.length]
    shots.push({start:cursor,name})
    lastName=name
    cursor=until
    fixedRun=0
  }

  // 1. Opening Launch Shot (t=0): locked low 3/4-front camera focused right on the starting R32,
  // lingering ~2.0s after the launching car blasts out of frame!
  const s0=samples[0].s,sLaunchCam=s0+22.0
  const camPos0=[x(sLaunchCam)-3.75,y(sLaunchCam)+1.05,-sLaunchCam]
  const look0=[x(s0+5)-.5,y(s0+5)+.52,-(s0+5)]
  let launchExitT=-1
  if(pointInFixedFrustum(camPos0,look0,31,16/9,framePos(samples[0]))){
    for(let t=.1;t<=Math.min(endAll,6.0);t+=.05){
      const fr=samples[findSampleIndex(samples,t)]
      if(!pointInFixedFrustum(camPos0,look0,31,16/9,framePos(fr))){launchExitT=t;break}
    }
  }
  if(launchExitT>1.5&&launchExitT+1.95<endAll){
    shots.push({start:0,name:'发车定机',tripod:[sLaunchCam,-3.75,1.05],fixed:{look:look0,fov:31}})
    lastName='发车定机'
    cursor=launchExitT+1.95
    fixedRun=1
  }else{
    addRolling(Math.min(endAll,4.8))
  }

  // 2. Main Coastal Run (~6s 3-act fixed shots with ~2s pre-entry and ~2s post-exit holds!)
  const cycle=[0,1,2,4,0,1,2,3]
  let cyclePos=0
  while(cursor<endAll-5.5){
    if(fixedRun>=11&&cursor+9.0<endAll){
      addRolling(5.2)
      continue
    }
    if(cursor-lastSBendEnd>=16.0&&lastName!=='S弯摇摄'){
      const sb=buildSBendPanShot(samples,cursor)
      if(sb){
        shots.push(sb.shot)
        cursor=sb.endT
        lastSBendEnd=sb.endT
        lastName=sb.shot.name
        sideToggle=-sideToggle
        fixedRun++
        continue
      }
    }
    let placed=false
    for(let attempt=0;attempt<cycle.length;attempt++){
      const kind=cycle[(cyclePos+attempt)%cycle.length]
      if(kind===3&&cursor-lastVistaEnd<24.0)continue
      for(const side of [sideToggle,-sideToggle]){
        const cand=buildThreeActFixed(samples,cursor,kind,side)
        if(cand&&cand.shot.name!==lastName){
          shots.push(cand.shot)
          if(kind===3)lastVistaEnd=cand.endT
          cursor=cand.endT
          lastName=cand.shot.name
          sideToggle=-side
          cyclePos=(cyclePos+attempt+1)%cycle.length
          fixedRun++
          placed=true
          break
        }
      }
      if(placed)break
    }
    if(!placed)addRolling(4.8)
  }
  if(endAll>cursor+.8){
    if(!(shots.length&&!shots.at(-1).tripod)){
      shots.push({start:cursor,name:'侧前领航'})
    }
  }else if(!shots.length){
    shots.push({start:0,name:'侧前领航'})
  }
  return shots
}

export const views=['自动','追随','领航','车头特写','侧后特写','俯拍','车内']
export function direct(cam,car,shot){
  const {s,offset,heading,time,speed}=car
  const cx=x(s)+offset,cz=-s,cy=y(s)
  const angle=.7*tangent(s)+.3*heading
  const fx=Math.sin(heading),fz=-Math.cos(heading)
  let fov=40,gain=1,doppler=1
  const drift=Math.sin(time*.45)
  if(shot.tripod){
    const [station,lateral,height]=shot.tripod
    const ex=x(station)+lateral,ey=y(station)+height,ez=-station
    cam.position.set(ex,ey,ez)
    const dx=ex-cx,dy=ey-(cy+.45),dz=ez-cz
    const range=Math.hypot(dx,dy,dz)
    const cutIn=smooth(shot.start,shot.start+.32,time)
    gain=cutIn*Math.min(1,.18+24/(range+13))
    if(range>.5&&speed>1){
      const vx=fx*speed,vz=fz*speed
      const radial=Math.max(-48,Math.min(48,(vx*dx+vz*dz)/range))
      doppler=Math.max(.88,Math.min(1.13,343/(343-radial)))
    }
    if(shot.pan){
      const {look,fov:pf}=evalFixedAimAndFOV(shot,car,[ex,ey,ez])
      cam.lookAt(...look)
      fov=pf
    }else if(shot.fixed){
      cam.lookAt(...shot.fixed.look)
      fov=shot.fixed.fov
    }else{
      cam.lookAt(cx,cy+.72,cz)
      fov=34
    }
  }else{
    const sideWing=s>-2315&&s<-2005?-2.85:-3.65
    const rigs={
      '侧前领航':[6.2+.5*drift,-2.15,.90+.14*drift,32],
      '领航':[7.8+drift,-2.2,1.18+.28*drift,31],
      '侧翼跟拍':[.35+.25*drift,sideWing,.80+.10*drift,36],
      '追随':[-8.6,1.35*drift,2.65,40],
      '车头特写':[4.5+.30*drift,1.02+.24*drift,.66+.08*drift,34],
      '侧后特写':[-4.4,-2.25+.30*drift,1.02,37],
      '俯拍':[-10,2.8*drift,6.7,43]
    }
    const [forward,side,h,lens]=rigs[shot.name]??rigs['追随']
    const station=s+forward*Math.cos(angle)-side*Math.sin(angle)
    const lateral=cx+forward*Math.sin(angle)+side*Math.cos(angle)-x(station)
    cam.position.set(x(station)+Math.max(-4.45,Math.min(4.45,lateral)),y(station)+h,-station)
    const focus=shot.name==='车头特写'?1.35:shot.name==='侧前领航'?.45:shot.name==='侧后特写'?-1.1:0
    cam.lookAt(cx+focus*fx,y(s+focus*Math.cos(heading))+.72,cz+focus*fz)
    fov=lens
  }
  cam.fov=Math.min(105,2*Math.atan(Math.tan(fov*Math.PI/360)*Math.max(1,1.6/cam.aspect))*180/Math.PI)
  cam.updateProjectionMatrix()
  return {gain,doppler}
}
